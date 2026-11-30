package availability

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/uptrace/bun"
)

// MemoryStore is a deterministic Store fake for handler/service tests
// and local development. It is not a production rate-limit or
// availability store; production wiring supplies a database-backed
// Store. The mutex makes the adversarial volume tests safe under the
// race detector.
type MemoryStore struct {
	mu            sync.RWMutex
	providers     map[string]Provider
	bySubject     map[string]string
	blocks        map[string][]Block
	blockRecords  map[string]BlockRecord
	overrides     map[string]OverrideRecord
	overrideLists map[string][]Override
	bookings      map[string][]BookingMarker
	settings      map[string]Settings
	err           error
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		providers:     make(map[string]Provider),
		bySubject:     make(map[string]string),
		blocks:        make(map[string][]Block),
		blockRecords:  make(map[string]BlockRecord),
		overrides:     make(map[string]OverrideRecord),
		overrideLists: make(map[string][]Override),
		bookings:      make(map[string][]BookingMarker),
		settings:      make(map[string]Settings),
	}
}

// SetError makes subsequent store operations fail with err. It is a
// test seam for fail-closed behavior.
func (s *MemoryStore) SetError(err error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

// PutProvider seeds or replaces a provider.
func (s *MemoryStore) PutProvider(provider Provider) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.providers[provider.ID] = provider
	for id, record := range s.blockRecords {
		if record.Block.ProviderID == provider.ID {
			record.Provider = provider
			s.blockRecords[id] = record
		}
	}
	s.mu.Unlock()
}

// PutBlocks replaces the blocks for a provider.
func (s *MemoryStore) PutBlocks(providerID string, blocks []Block) {
	if s == nil {
		return
	}
	s.mu.Lock()
	copied := make([]Block, 0, len(blocks))
	for i, block := range blocks {
		if block.ProviderID == "" {
			block.ProviderID = providerID
		}
		if block.ID == "" {
			block.ID = providerID + "-block-" + strconv.Itoa(i)
		}
		copied = append(copied, block)
		s.blockRecords[block.ID] = BlockRecord{Block: block, Provider: s.providers[providerID]}
	}
	s.blocks[providerID] = copied
	s.mu.Unlock()
}

// PutOverrides replaces the overrides for a provider.
func (s *MemoryStore) PutOverrides(providerID string, overrides []Override) {
	if s == nil {
		return
	}
	s.mu.Lock()
	for id, record := range s.overrides {
		if record.Override.ProviderID == providerID {
			delete(s.overrides, id)
		}
	}
	s.overridesForProviderLocked(providerID, overrides)
	s.mu.Unlock()
}

// PutOverride seeds one direct-row fixture without discarding sibling
// overrides for the same provider.
func (s *MemoryStore) PutOverride(record OverrideRecord) {
	if s == nil {
		return
	}
	s.mu.Lock()
	providerID := record.Override.ProviderID
	if providerID == "" {
		providerID = record.Provider.ID
		record.Override.ProviderID = providerID
	}
	if record.Provider.ID == "" {
		record.Provider = s.providers[providerID]
	}
	s.overrides[record.Override.ID] = record
	list := s.overrideLists[providerID]
	replaced := false
	for i, existing := range list {
		if existing.ID == record.Override.ID {
			list[i] = record.Override
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, record.Override)
	}
	s.overrideLists[providerID] = list
	s.mu.Unlock()
}

// PutBookings replaces conflict markers for a provider.
func (s *MemoryStore) PutBookings(providerID string, bookings []BookingMarker) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.bookings[providerID] = append([]BookingMarker(nil), bookings...)
	s.mu.Unlock()
}

// ResolveProvider implements Store.
func (s *MemoryStore) ResolveProvider(_ context.Context, providerID string) (Provider, error) {
	if s == nil {
		return Provider{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Provider{}, s.err
	}
	provider, ok := s.providers[providerID]
	if !ok {
		return Provider{}, ErrProviderNotFound
	}
	return provider, nil
}

// LoadSchedule implements Store.
func (s *MemoryStore) LoadSchedule(_ context.Context, providerID string, _, _ time.Time) (Schedule, error) {
	if s == nil {
		return Schedule{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Schedule{}, s.err
	}
	provider, ok := s.providers[providerID]
	if !ok {
		return Schedule{}, ErrProviderNotFound
	}
	return Schedule{
		Provider:  provider,
		Blocks:    append([]Block(nil), s.blocks[providerID]...),
		Overrides: append([]Override(nil), s.overrideLists[providerID]...),
		Bookings:  append([]BookingMarker(nil), s.bookings[providerID]...),
	}, nil
}

// LoadScheduleWithCaller implements ScheduleSnapshotStore for hermetic
// tests. The map read lock covers both the ownership resolution and the
// provider/schedule read, so a fixture cannot change between them.
func (s *MemoryStore) LoadScheduleWithCaller(ctx context.Context, providerID string, _, _ time.Time, caller Caller, resolver IdentityResolver) (Schedule, Caller, error) {
	if s == nil {
		return Schedule{}, caller, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Schedule{}, caller, s.err
	}
	resolved, err := resolveCallerInSnapshot(ctx, bun.Tx{}, caller, resolver)
	if err != nil {
		return Schedule{}, resolved, err
	}
	provider, ok := s.providers[providerID]
	if !ok {
		return Schedule{}, resolved, ErrProviderNotFound
	}
	return Schedule{
		Provider:  provider,
		Blocks:    append([]Block(nil), s.blocks[providerID]...),
		Overrides: append([]Override(nil), s.overrideLists[providerID]...),
		Bookings:  append([]BookingMarker(nil), s.bookings[providerID]...),
	}, resolved, nil
}

// ReadOverride implements Store.
func (s *MemoryStore) ReadBlock(_ context.Context, blockID string) (BlockRecord, error) {
	if s == nil {
		return BlockRecord{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return BlockRecord{}, s.err
	}
	record, ok := s.blockRecords[blockID]
	if !ok {
		return BlockRecord{}, ErrBlockNotFound
	}
	return record, nil
}

// ReadBlockWithCaller implements BlockSnapshotStore.
func (s *MemoryStore) ReadBlockWithCaller(ctx context.Context, blockID string, caller Caller, resolver IdentityResolver) (BlockRecord, Caller, error) {
	if s == nil {
		return BlockRecord{}, caller, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return BlockRecord{}, caller, s.err
	}
	resolved, err := resolveCallerInSnapshot(ctx, bun.Tx{}, caller, resolver)
	if err != nil {
		return BlockRecord{}, resolved, err
	}
	record, ok := s.blockRecords[blockID]
	if !ok {
		return BlockRecord{}, resolved, ErrBlockNotFound
	}
	return record, resolved, nil
}

func (s *MemoryStore) ReadOverride(_ context.Context, overrideID string) (OverrideRecord, error) {
	if s == nil {
		return OverrideRecord{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return OverrideRecord{}, s.err
	}
	record, ok := s.overrides[overrideID]
	if !ok {
		return OverrideRecord{}, ErrOverrideNotFound
	}
	return record, nil
}

// ReadOverrideWithCaller implements OverrideSnapshotStore.
func (s *MemoryStore) ReadOverrideWithCaller(ctx context.Context, overrideID string, caller Caller, resolver IdentityResolver) (OverrideRecord, Caller, error) {
	if s == nil {
		return OverrideRecord{}, caller, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return OverrideRecord{}, caller, s.err
	}
	resolved, err := resolveCallerInSnapshot(ctx, bun.Tx{}, caller, resolver)
	if err != nil {
		return OverrideRecord{}, resolved, err
	}
	record, ok := s.overrides[overrideID]
	if !ok {
		return OverrideRecord{}, resolved, ErrOverrideNotFound
	}
	return record, resolved, nil
}

func (s *MemoryStore) overridesForProviderLocked(providerID string, incoming []Override) {
	filtered := make([]Override, 0, len(incoming))
	for _, override := range incoming {
		if override.ProviderID == "" {
			override.ProviderID = providerID
		}
		if override.ProviderID != providerID {
			continue
		}
		filtered = append(filtered, override)
		if override.ID != "" {
			s.overrides[override.ID] = OverrideRecord{Override: override, Provider: s.providers[providerID]}
		}
	}
	s.overrideLists[providerID] = filtered
}

var _ Store = (*MemoryStore)(nil)
var _ BlockReader = (*MemoryStore)(nil)
var _ ScheduleSnapshotStore = (*MemoryStore)(nil)
var _ OverrideSnapshotStore = (*MemoryStore)(nil)
var _ BlockSnapshotStore = (*MemoryStore)(nil)
var _ BlockWriter = (*MemoryStore)(nil)
var _ OverrideWriter = (*MemoryStore)(nil)
var _ SettingsWriter = (*MemoryStore)(nil)
var _ SettingsReader = (*MemoryStore)(nil)
var _ SubjectProviderResolver = (*MemoryStore)(nil)

// PutProviderBySubject seeds the subject-binding fixture (TKT-293b):
// subject → provider id, mirroring providers.user_id.
func (s *MemoryStore) PutProviderBySubject(subject, providerID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.bySubject[subject] = providerID
	s.mu.Unlock()
}

// ResolveProviderBySubject implements SubjectProviderResolver.
func (s *MemoryStore) ResolveProviderBySubject(_ context.Context, subject string) (Provider, error) {
	if s == nil {
		return Provider{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Provider{}, s.err
	}
	id, ok := s.bySubject[subject]
	if !ok {
		return Provider{}, ErrProviderNotFound
	}
	provider, ok := s.providers[id]
	if !ok {
		return Provider{}, ErrProviderNotFound
	}
	return provider, nil
}

func (s *MemoryStore) InsertBlock(ctx context.Context, callerTenant string, block Block, slotDurationMinutes int) (Block, error) {
	if s == nil {
		return Block{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Block{}, err
	}
	if err := ValidateBlock(block, slotDurationMinutes); err != nil {
		return Block{}, &ValidationError{Msg: err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Block{}, s.err
	}
	if _, ok := s.providers[block.ProviderID]; !ok {
		return Block{}, ErrProviderNotFound
	}
	if block.ID == "" {
		block.ID = block.ProviderID + "-block-" + string(rune('a'+len(s.blocks[block.ProviderID])))
	}
	s.blocks[block.ProviderID] = append(s.blocks[block.ProviderID], block)
	s.blockRecords[block.ID] = BlockRecord{Block: block, Provider: s.providers[block.ProviderID]}
	return block, nil
}

func (s *MemoryStore) UpdateBlock(ctx context.Context, callerTenant, providerID string, block Block, slotDurationMinutes int) (Block, error) {
	if s == nil {
		return Block{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Block{}, err
	}
	if err := ValidateBlock(block, slotDurationMinutes); err != nil {
		return Block{}, &ValidationError{Msg: err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Block{}, s.err
	}
	list := s.blocks[providerID]
	for i, existing := range list {
		if existing.ID == block.ID {
			block.ProviderID = providerID
			list[i] = block
			s.blocks[providerID] = list
			s.blockRecords[block.ID] = BlockRecord{Block: block, Provider: s.providers[providerID]}
			return block, nil
		}
	}
	return Block{}, ErrBlockNotFound
}

func (s *MemoryStore) DeleteBlock(ctx context.Context, callerTenant, providerID, blockID string) error {
	if s == nil {
		return ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	list := s.blocks[providerID]
	for i, existing := range list {
		if existing.ID == blockID {
			s.blocks[providerID] = append(list[:i], list[i+1:]...)
			delete(s.blockRecords, blockID)
			return nil
		}
	}
	return ErrBlockNotFound
}

func (s *MemoryStore) InsertOverride(ctx context.Context, callerTenant string, override Override, slotDurationMinutes int) (Override, error) {
	if s == nil {
		return Override{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Override{}, err
	}
	if err := validateOverrideShape(override, slotDurationMinutes); err != nil {
		return Override{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Override{}, s.err
	}
	if _, ok := s.providers[override.ProviderID]; !ok {
		return Override{}, ErrProviderNotFound
	}
	if override.ID == "" {
		override.ID = override.ProviderID + "-override-" + string(rune('a'+len(s.overrideLists[override.ProviderID])))
	}
	s.overrideLists[override.ProviderID] = append(s.overrideLists[override.ProviderID], override)
	s.overrides[override.ID] = OverrideRecord{Override: override, Provider: s.providers[override.ProviderID]}
	return override, nil
}

func (s *MemoryStore) UpdateOverride(ctx context.Context, callerTenant, providerID string, override Override, slotDurationMinutes int) (Override, error) {
	if s == nil {
		return Override{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Override{}, err
	}
	if err := validateOverrideShape(override, slotDurationMinutes); err != nil {
		return Override{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Override{}, s.err
	}
	list := s.overrideLists[providerID]
	for i, existing := range list {
		if existing.ID == override.ID {
			override.ProviderID = providerID
			list[i] = override
			s.overrideLists[providerID] = list
			s.overrides[override.ID] = OverrideRecord{Override: override, Provider: s.providers[providerID]}
			return override, nil
		}
	}
	return Override{}, ErrOverrideNotFound
}

func (s *MemoryStore) DeleteOverride(ctx context.Context, callerTenant, providerID, overrideID string) error {
	if s == nil {
		return ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	list := s.overrideLists[providerID]
	for i, existing := range list {
		if existing.ID == overrideID {
			s.overrideLists[providerID] = append(list[:i], list[i+1:]...)
			delete(s.overrides, overrideID)
			return nil
		}
	}
	return ErrOverrideNotFound
}

// GetSettings implements SettingsReader.
func (s *MemoryStore) GetSettings(_ context.Context, providerID string) (Settings, error) {
	if s == nil {
		return Settings{}, ErrStoreUnavailable
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.err != nil {
		return Settings{}, s.err
	}
	settings, ok := s.settings[providerID]
	if !ok {
		return Settings{}, ErrSettingsNotFound
	}
	return settings, nil
}

// PutSettings implements SettingsWriter.
func (s *MemoryStore) PutSettings(ctx context.Context, callerTenant string, settings Settings) (Settings, error) {
	if s == nil {
		return Settings{}, ErrStoreUnavailable
	}
	if err := checkWriteScope(ctx, callerTenant); err != nil {
		return Settings{}, err
	}
	if settings.SlotDurationMinutes <= 0 {
		return Settings{}, validationErrorf("slot_duration_minutes must be positive")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return Settings{}, s.err
	}
	if _, ok := s.providers[settings.ProviderID]; !ok {
		return Settings{}, ErrProviderNotFound
	}
	s.settings[settings.ProviderID] = settings
	return settings, nil
}
