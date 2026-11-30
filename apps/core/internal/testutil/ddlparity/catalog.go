// Package ddlparity builds a small, ordered PostgreSQL catalog from the
// reviewed template migration chain and compares it with Bun model metadata.
// It contains no test entry point: the two TKT-149/TKT-154 gate tests invoke
// it so there is one parser and still no third parallel gate.
package ddlparity

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/uptrace/bun"
)

// Column is the normalized subset required by the model≡SQL contract.
type Column struct {
	Type       string
	Nullable   bool
	Default    string
	PrimaryKey bool
}

// ForeignKey is a SQL-declared FK. Logical relationships that have no
// REFERENCES clause are intentionally not represented here.
type ForeignKey struct {
	Name          string
	Columns       []string
	TargetTable   string
	TargetColumns []string
}

// Catalog is an ordered-effect schema snapshot. Apply must be called in
// migration order; later CREATE/ALTER statements mutate the prior state.
type Catalog struct {
	Tables      map[string]map[string]Column
	ForeignKeys map[string][]ForeignKey
	// Public reports the public-table mode (TKT-103g AC7): the catalog
	// accepts public.* tables (e.g. public.tenants). The zero value is
	// the shipped tenant-template mode.
	Public bool
}

func NewCatalog() Catalog {
	return Catalog{
		Tables:      make(map[string]map[string]Column),
		ForeignKeys: make(map[string][]ForeignKey),
	}
}

// NewPublicCatalog returns a Catalog in public-table mode: it accepts
// public.* CREATE/ALTER statements (schema stripped, matching Bun's
// schema-qualified model key bun:"table:public.tenants").
func NewPublicCatalog() Catalog {
	c := NewCatalog()
	c.Public = true
	return c
}

var (
	createTableRE = regexp.MustCompile(`(?is)^CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-zA-Z_][a-zA-Z0-9_$]*(?:\.[a-zA-Z_][a-zA-Z0-9_$]*){0,2})\s*\((.*)\)\s*$`)
	alterTableRE  = regexp.MustCompile(`(?is)^ALTER\s+TABLE\s+([a-zA-Z_][a-zA-Z0-9_$]*(?:\.[a-zA-Z_][a-zA-Z0-9_$]*){0,2})\s+(.+)$`)
	identifierRE  = regexp.MustCompile(`(?i)^"([a-zA-Z_][a-zA-Z0-9_$]*)"$`)
	columnTypeRE  = regexp.MustCompile(`(?i)^ALTER\s+COLUMN\s+([a-zA-Z_][a-zA-Z0-9_$]*)\s+TYPE\s+([a-zA-Z0-9_ ]+(?:\([^)]*\))?)(?:\s+USING\b.*)?$`)
	defaultRE     = regexp.MustCompile(`(?i)\bDEFAULT\b`)
	typeCastRE    = regexp.MustCompile(`(?is)^(.+)::[a-z_][a-z0-9_ ]*(?:\([^)]*\))?$`)
)

// Apply executes the catalog-relevant subset of one migration. Public
// platform DDL and index DDL are intentionally outside the tenant-template
// catalog. The parser understands the reviewed CREATE/ALTER forms used by
// 000001, 000017, 000020, and the TKT-154 convergence migration.
func (c *Catalog) Apply(sqlText string) error {
	statements, err := splitStatements(stripLineComments(sqlText))
	if err != nil {
		return err
	}
	for _, statement := range statements {
		if err := c.applyStatement(statement); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) applyStatement(statement string) error {
	upper := strings.ToUpper(statement)
	if strings.HasPrefix(upper, "CREATE TABLE") {
		match := createTableRE.FindStringSubmatch(statement)
		if match == nil {
			return fmt.Errorf("parse CREATE TABLE statement: %q", statement)
		}
		if !c.acceptTable(match[1]) {
			return nil
		}
		table := tableIdentifier(match[1])
		if _, exists := c.Tables[table]; exists {
			return fmt.Errorf("duplicate CREATE TABLE for template table %q", table)
		}
		columns := make(map[string]Column)
		if err := c.applyCreateBody(table, match[2], columns); err != nil {
			return err
		}
		c.Tables[table] = columns
		return nil
	}
	if strings.HasPrefix(upper, "ALTER TABLE") {
		match := alterTableRE.FindStringSubmatch(statement)
		if match == nil {
			return fmt.Errorf("parse ALTER TABLE statement: %q", statement)
		}
		if !c.acceptTable(match[1]) {
			return nil
		}
		return c.applyAlter(tableIdentifier(match[1]), match[2])
	}
	return nil
}

func (c *Catalog) applyCreateBody(table, body string, columns map[string]Column) error {
	for _, definition := range splitTopLevel(body, ',') {
		definition = strings.TrimSpace(definition)
		if definition == "" {
			continue
		}
		upper := strings.ToUpper(definition)
		if strings.HasPrefix(upper, "CONSTRAINT") || strings.HasPrefix(upper, "PRIMARY KEY") || strings.HasPrefix(upper, "FOREIGN KEY") {
			if err := c.applyTableConstraint(table, definition, columns); err != nil {
				return err
			}
			continue
		}
		column, err := parseColumnDefinition(definition)
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		columns[column.name] = column.contract
	}
	return nil
}

func (c *Catalog) applyTableConstraint(table, definition string, columns map[string]Column) error {
	body := definition
	constraintName := ""
	if strings.HasPrefix(strings.ToUpper(body), "CONSTRAINT") {
		fields := strings.Fields(body)
		if len(fields) < 3 {
			return fmt.Errorf("%s: malformed table constraint %q", table, definition)
		}
		constraintName = unquoteIdentifier(fields[1])
		body = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(definition), fields[0]))
		body = strings.TrimSpace(strings.TrimPrefix(body, fields[1]))
	}
	upper := strings.ToUpper(body)
	switch {
	case strings.HasPrefix(upper, "PRIMARY KEY"):
		names, err := parenthesizedColumnList(body)
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		for _, name := range names {
			column, ok := columns[name]
			if !ok {
				return fmt.Errorf("%s primary key references unknown column %q", table, name)
			}
			column.PrimaryKey = true
			column.Nullable = false
			columns[name] = column
		}
	case strings.HasPrefix(upper, "FOREIGN KEY"):
		fk, err := parseForeignKey(constraintName, body)
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		c.ForeignKeys[table] = append(c.ForeignKeys[table], fk)
	}
	return nil
}

func (c *Catalog) applyAlter(table, operation string) error {
	columns, ok := c.Tables[table]
	if !ok {
		return fmt.Errorf("ALTER TABLE references unknown template table %q (catalog=%v)", table, c.Tables)
	}
	upper := strings.ToUpper(operation)
	switch {
	case strings.HasPrefix(upper, "ADD COLUMN"):
		definition := strings.TrimSpace(operation[len("ADD COLUMN"):])
		definition = regexp.MustCompile(`(?i)^IF\s+NOT\s+EXISTS\s+`).ReplaceAllString(definition, "")
		column, err := parseColumnDefinition(definition)
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
		if _, exists := columns[column.name]; !exists {
			columns[column.name] = column.contract
		}
		return nil
	case strings.HasPrefix(upper, "DROP COLUMN"):
		definition := strings.TrimSpace(operation[len("DROP COLUMN"):])
		definition = regexp.MustCompile(`(?i)^IF\s+EXISTS\s+`).ReplaceAllString(definition, "")
		name := columnName(strings.TrimSpace(definition))
		if name == "" {
			return fmt.Errorf("%s: malformed DROP COLUMN %q", table, operation)
		}
		if _, exists := columns[name]; !exists {
			return fmt.Errorf("%s DROP COLUMN references unknown column %q", table, name)
		}
		delete(columns, name)
		return nil
	case strings.HasPrefix(upper, "ADD CONSTRAINT"):
		definition := strings.TrimSpace(operation[len("ADD CONSTRAINT"):])
		fields := strings.Fields(definition)
		if len(fields) < 2 {
			return fmt.Errorf("%s: malformed ADD CONSTRAINT %q", table, operation)
		}
		name := unquoteIdentifier(fields[0])
		body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(definition), fields[0]))
		if strings.HasPrefix(strings.ToUpper(body), "FOREIGN KEY") {
			fk, err := parseForeignKey(name, body)
			if err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
			c.ForeignKeys[table] = append(c.ForeignKeys[table], fk)
			return nil
		}
		return c.applyTableConstraint(table, body, columns)
	case strings.HasPrefix(upper, "ALTER COLUMN"):
		match := columnTypeRE.FindStringSubmatch(operation)
		if match != nil {
			column, exists := columns[unquoteIdentifier(match[1])]
			if !exists {
				return fmt.Errorf("%s ALTER COLUMN references unknown column %q", table, match[1])
			}
			column.Type = NormalizeType(match[2])
			columns[columnName(match[1])] = column
			return nil
		}
		fields := strings.Fields(operation)
		if len(fields) < 4 {
			return fmt.Errorf("%s: unsupported ALTER COLUMN %q", table, operation)
		}
		name := columnName(fields[2])
		column, exists := columns[name]
		if !exists {
			return fmt.Errorf("%s ALTER COLUMN references unknown column %q", table, name)
		}
		action := strings.ToUpper(strings.Join(fields[3:], " "))
		switch {
		case action == "SET NOT NULL":
			column.Nullable = false
		case action == "DROP NOT NULL":
			column.Nullable = true
		case strings.HasPrefix(action, "SET DEFAULT "):
			column.Default = NormalizeDefault(operation[strings.Index(strings.ToUpper(operation), "SET DEFAULT ")+len("SET DEFAULT "):])
		case action == "DROP DEFAULT":
			column.Default = ""
		default:
			return fmt.Errorf("%s: unsupported ALTER COLUMN %q", table, operation)
		}
		columns[name] = column
		return nil
	default:
		return fmt.Errorf("%s: unsupported ALTER TABLE operation %q", table, operation)
	}
}

// FromBun converts Bun's reflected table metadata into the same contract.
func FromBun(db *bun.DB, model any) (string, map[string]Column, error) {
	typ := reflect.TypeOf(model)
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	table := db.Table(typ)
	if table == nil {
		return "", nil, fmt.Errorf("Bun did not register %T", model)
	}
	columns := make(map[string]Column, len(table.FieldMap))
	for name, field := range table.FieldMap {
		sqlType := field.CreateTableSQLType
		if sqlType == "" {
			sqlType = field.UserSQLType
		}
		if sqlType == "" {
			sqlType = field.DiscoveredSQLType
		}
		columns[name] = Column{
			Type:       NormalizeType(sqlType),
			Nullable:   !field.NotNull && !field.IsPK,
			Default:    NormalizeDefault(field.SQLDefault),
			PrimaryKey: field.IsPK,
		}
	}
	return table.Name, columns, nil
}

// Difference is one actionable model≡SQL mismatch.
type Difference struct {
	Location string
	Expected string
	Actual   string
}

func (d Difference) Error() string {
	return fmt.Sprintf("%s expected=%q actual=%q", d.Location, d.Expected, d.Actual)
}

// Compare checks table/column presence in both directions and compares every
// required column attribute. Foreign keys are compared separately because Bun
// models do not declare database FK constraints.
func Compare(model, sqlCatalog Catalog) []Difference {
	var differences []Difference
	for table, modelColumns := range model.Tables {
		sqlColumns, exists := sqlCatalog.Tables[table]
		if !exists {
			differences = append(differences, Difference{Location: table, Expected: "table", Actual: "<missing>"})
			continue
		}
		for column, expected := range modelColumns {
			actual, exists := sqlColumns[column]
			if !exists {
				differences = append(differences, Difference{Location: table + "." + column, Expected: "column", Actual: "<missing>"})
				continue
			}
			if expected.Type != actual.Type {
				differences = append(differences, Difference{Location: table + "." + column + ".type", Expected: expected.Type, Actual: actual.Type})
			}
			if expected.Nullable != actual.Nullable {
				differences = append(differences, Difference{Location: table + "." + column + ".nullable", Expected: fmt.Sprint(expected.Nullable), Actual: fmt.Sprint(actual.Nullable)})
			}
			if expected.Default != actual.Default {
				differences = append(differences, Difference{Location: table + "." + column + ".default", Expected: expected.Default, Actual: actual.Default})
			}
			if expected.PrimaryKey != actual.PrimaryKey {
				differences = append(differences, Difference{Location: table + "." + column + ".pk", Expected: fmt.Sprint(expected.PrimaryKey), Actual: fmt.Sprint(actual.PrimaryKey)})
			}
		}
		for column := range sqlColumns {
			if _, exists := modelColumns[column]; !exists {
				differences = append(differences, Difference{Location: table + "." + column, Expected: "<missing>", Actual: "column"})
			}
		}
	}
	for table := range sqlCatalog.Tables {
		if _, exists := model.Tables[table]; !exists {
			differences = append(differences, Difference{Location: table, Expected: "<missing>", Actual: "table"})
		}
	}

	for table, modelFKs := range model.ForeignKeys {
		actual := sqlCatalog.ForeignKeys[table]
		if !equalForeignKeys(modelFKs, actual) {
			differences = append(differences, Difference{Location: table + ".foreign_keys", Expected: formatForeignKeys(modelFKs), Actual: formatForeignKeys(actual)})
		}
	}
	for table, sqlFKs := range sqlCatalog.ForeignKeys {
		if _, exists := model.ForeignKeys[table]; !exists {
			differences = append(differences, Difference{Location: table + ".foreign_keys", Expected: "<none>", Actual: formatForeignKeys(sqlFKs)})
		}
		for _, fk := range sqlFKs {
			target := sqlCatalog.Tables[fk.TargetTable]
			if target == nil {
				differences = append(differences, Difference{Location: table + ".foreign_keys." + fk.Name + ".target", Expected: fk.TargetTable, Actual: "<missing>"})
				continue
			}
			source := sqlCatalog.Tables[table]
			if len(fk.Columns) != len(fk.TargetColumns) {
				differences = append(differences, Difference{Location: table + ".foreign_keys." + fk.Name, Expected: fmt.Sprint(len(fk.Columns)), Actual: fmt.Sprint(len(fk.TargetColumns))})
				continue
			}
			for i := range fk.Columns {
				sourceColumn, sourceOK := source[fk.Columns[i]]
				targetColumn, targetOK := target[fk.TargetColumns[i]]
				if !sourceOK || !targetOK {
					differences = append(differences, Difference{Location: table + ".foreign_keys." + fk.Name, Expected: fk.TargetTable + "." + fk.TargetColumns[i], Actual: "<missing>"})
					continue
				}
				if sourceColumn.Type != targetColumn.Type {
					differences = append(differences, Difference{Location: table + "." + fk.Columns[i] + ".fk_type", Expected: targetColumn.Type, Actual: sourceColumn.Type})
				}
			}
		}
	}
	sort.Slice(differences, func(i, j int) bool { return differences[i].Location < differences[j].Location })
	return differences
}

// Select returns a catalog containing only the named tables.
func (c Catalog) Select(tables ...string) Catalog {
	out := NewCatalog()
	for _, table := range tables {
		if columns, exists := c.Tables[table]; exists {
			out.Tables[table] = columns
		}
		if fks, exists := c.ForeignKeys[table]; exists {
			out.ForeignKeys[table] = fks
		}
	}
	return out
}

type parsedColumn struct {
	name     string
	contract Column
}

func parseColumnDefinition(definition string) (parsedColumn, error) {
	fields := strings.Fields(definition)
	if len(fields) < 2 {
		return parsedColumn{}, fmt.Errorf("malformed column definition %q", definition)
	}
	name := unquoteIdentifier(fields[0])
	sqlType := fields[1]
	typeEnd := 2
	upperType := strings.ToUpper(sqlType)
	if (upperType == "TIMESTAMP" || upperType == "TIME") && len(fields) > 4 && strings.EqualFold(fields[2], "WITH") && strings.EqualFold(fields[3], "TIME") && strings.EqualFold(fields[4], "ZONE") {
		typeEnd = 5
	} else if upperType == "DOUBLE" && len(fields) > 2 && strings.EqualFold(fields[2], "PRECISION") {
		typeEnd = 3
	}
	rest := strings.TrimSpace(strings.Join(fields[typeEnd:], " "))
	column := Column{Type: NormalizeType(sqlType), Nullable: true}
	if match := defaultRE.FindStringIndex(rest); match != nil {
		value := clauseEnd(rest[match[1]:])
		column.Default = NormalizeDefault(value)
	}
	if hasTopLevelKeyword(rest, "NOT NULL") || hasTopLevelKeyword(rest, "PRIMARY KEY") {
		column.Nullable = false
	}
	if hasTopLevelKeyword(rest, "PRIMARY KEY") {
		column.PrimaryKey = true
	}
	return parsedColumn{name: name, contract: column}, nil
}

func parseForeignKey(name, definition string) (ForeignKey, error) {
	open := strings.Index(definition, "(")
	if open < 0 {
		return ForeignKey{}, fmt.Errorf("malformed FOREIGN KEY %q", definition)
	}
	close := matchingParen(definition, open)
	if close < 0 {
		return ForeignKey{}, fmt.Errorf("malformed FOREIGN KEY columns %q", definition)
	}
	columns := splitIdentifiers(definition[open+1 : close])
	rest := strings.TrimSpace(definition[close+1:])
	references := regexp.MustCompile(`(?is)^REFERENCES\s+([a-zA-Z_][a-zA-Z0-9_$]*(?:\.[a-zA-Z_][a-zA-Z0-9_$]*){0,2})\s*\(([^)]*)\)`).FindStringSubmatch(rest)
	if references == nil {
		return ForeignKey{}, fmt.Errorf("malformed FOREIGN KEY REFERENCES %q", definition)
	}
	return ForeignKey{
		Name:          name,
		Columns:       columns,
		TargetTable:   tableIdentifier(references[1]),
		TargetColumns: splitIdentifiers(references[2]),
	}, nil
}

func parenthesizedColumnList(definition string) ([]string, error) {
	open := strings.Index(definition, "(")
	if open < 0 {
		return nil, fmt.Errorf("missing primary-key column list in %q", definition)
	}
	close := matchingParen(definition, open)
	if close < 0 {
		return nil, fmt.Errorf("unterminated primary-key column list in %q", definition)
	}
	return splitIdentifiers(definition[open+1 : close]), nil
}

func NormalizeType(value string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(value), " "))
	switch normalized {
	case "timestamptz", "timestamp with time zone":
		return "timestamptz"
	case "timestamp", "timestamp without time zone":
		return "timestamp"
	case "bool":
		return "boolean"
	case "int", "int4":
		return "integer"
	case "int8":
		return "bigint"
	default:
		return normalized
	}
}

func NormalizeDefault(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	normalized = strings.TrimSuffix(normalized, "::text")
	if match := typeCastRE.FindStringSubmatch(normalized); match != nil {
		normalized = strings.TrimSpace(match[1])
	}
	if normalized == "current_timestamp" {
		return "now()"
	}
	return normalized
}

// acceptTable reports whether the catalog accepts this qualified table:
// template mode accepts tenant_template.* only; public mode accepts
// public.* only.
func (c *Catalog) acceptTable(qualified string) bool {
	if c.Public {
		return isPublicTable(qualified)
	}
	return isTemplateTable(qualified)
}

func isPublicTable(qualified string) bool {
	for _, part := range strings.Split(qualified, ".") {
		if strings.EqualFold(unquoteIdentifier(part), "public") {
			return true
		}
	}
	return false
}

func isTemplateTable(qualified string) bool {
	for _, part := range strings.Split(qualified, ".") {
		if strings.EqualFold(unquoteIdentifier(part), "tenant_template") {
			return true
		}
	}
	return false
}

func tableIdentifier(qualified string) string {
	parts := strings.Split(qualified, ".")
	return unquoteIdentifier(parts[len(parts)-1])
}

func unquoteIdentifier(value string) string {
	if match := identifierRE.FindStringSubmatch(value); match != nil {
		return match[1]
	}
	return value
}

func columnName(value string) string {
	return unquoteIdentifier(strings.Trim(value, `"`))
}

func splitIdentifiers(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := columnName(strings.TrimSpace(part)); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func splitTopLevel(value string, separator byte) []string {
	var parts []string
	start := 0
	depth := 0
	inSingle := false
	inDouble := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '(':
			if !inSingle && !inDouble {
				depth++
			}
		case ')':
			if !inSingle && !inDouble {
				depth--
			}
		case separator:
			if !inSingle && !inDouble && depth == 0 {
				parts = append(parts, value[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, value[start:])
	return parts
}

func stripLineComments(value string) string {
	var clean strings.Builder
	clean.Grow(len(value))
	inSingle := false
	inDouble := false
	inLineComment := false
	for i := 0; i < len(value); i++ {
		if inLineComment {
			if value[i] == '\n' {
				inLineComment = false
				clean.WriteByte('\n')
			}
			continue
		}
		if !inSingle && !inDouble && i+1 < len(value) && value[i] == '-' && value[i+1] == '-' {
			inLineComment = true
			clean.WriteByte(' ')
			i++
			continue
		}
		clean.WriteByte(value[i])
		switch value[i] {
		case '\'':
			if !inDouble {
				if inSingle && i+1 < len(value) && value[i+1] == '\'' {
					clean.WriteByte(value[i+1])
					i++
					continue
				}
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		}
	}
	return clean.String()
}

func splitStatements(value string) ([]string, error) {
	var statements []string
	start := 0
	depth := 0
	inSingle := false
	inDouble := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\'':
			if !inDouble {
				if inSingle && i+1 < len(value) && value[i+1] == '\'' {
					i++
					continue
				}
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '(':
			if !inSingle && !inDouble {
				depth++
			}
		case ')':
			if !inSingle && !inDouble {
				depth--
			}
		case ';':
			if !inSingle && !inDouble && depth == 0 {
				statement := strings.TrimSpace(value[start:i])
				if statement != "" {
					statements = append(statements, statement)
				}
				start = i + 1
			}
		}
	}
	if inSingle || inDouble || depth != 0 {
		return nil, fmt.Errorf("unterminated SQL quote or parenthesis")
	}
	if statement := strings.TrimSpace(value[start:]); statement != "" {
		statements = append(statements, statement)
	}
	return statements, nil
}

func clauseEnd(value string) string {
	depth := 0
	inSingle := false
	inDouble := false
	upper := strings.ToUpper(value)
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\'':
			if !inDouble {
				if inSingle && i+1 < len(value) && value[i+1] == '\'' {
					i++
					continue
				}
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '(':
			if !inSingle && !inDouble {
				depth++
			}
		case ')':
			if !inSingle && !inDouble {
				depth--
			}
		}
		if inSingle || inDouble || depth != 0 || i == 0 {
			continue
		}
		for _, keyword := range []string{" NOT NULL", " PRIMARY KEY", " UNIQUE", " REFERENCES", " CHECK", " COLLATE", " GENERATED"} {
			if strings.HasPrefix(upper[i:], keyword) {
				return strings.TrimSpace(value[:i])
			}
		}
		if strings.HasPrefix(upper[i:], " NULL") {
			return strings.TrimSpace(value[:i])
		}
	}
	return strings.TrimSpace(value)
}

func hasTopLevelKeyword(value, keyword string) bool {
	upperValue := strings.ToUpper(value)
	upperKeyword := strings.ToUpper(keyword)
	depth := 0
	inSingle := false
	inDouble := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\'':
			if !inDouble {
				if inSingle && i+1 < len(value) && value[i+1] == '\'' {
					i++
					continue
				}
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '(':
			if !inSingle && !inDouble {
				depth++
			}
		case ')':
			if !inSingle && !inDouble {
				depth--
			}
		}
		if !inSingle && !inDouble && depth == 0 && strings.HasPrefix(upperValue[i:], upperKeyword) {
			beforeOK := i == 0 || value[i-1] == ' ' || value[i-1] == '\n' || value[i-1] == '\t'
			end := i + len(upperKeyword)
			afterOK := end == len(value) || value[end] == ' ' || value[end] == '\n' || value[end] == '\t'
			if beforeOK && afterOK {
				return true
			}
		}
	}
	return false
}

func matchingParen(value string, open int) int {
	depth := 0
	inSingle := false
	for i := open; i < len(value); i++ {
		if value[i] == '\'' {
			if inSingle && i+1 < len(value) && value[i+1] == '\'' {
				i++
				continue
			}
			inSingle = !inSingle
			continue
		}
		if inSingle {
			continue
		}
		switch value[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func equalForeignKeys(left, right []ForeignKey) bool {
	if len(left) != len(right) {
		return false
	}
	leftKeys := make([]string, len(left))
	rightKeys := make([]string, len(right))
	for i := range left {
		leftKeys[i] = formatForeignKey(left[i])
	}
	for i := range right {
		rightKeys[i] = formatForeignKey(right[i])
	}
	sort.Strings(leftKeys)
	sort.Strings(rightKeys)
	for i := range leftKeys {
		if leftKeys[i] != rightKeys[i] {
			return false
		}
	}
	return true
}

func formatForeignKeys(keys []ForeignKey) string {
	values := make([]string, len(keys))
	for i, key := range keys {
		values[i] = formatForeignKey(key)
	}
	sort.Strings(values)
	return strings.Join(values, ",")
}

func formatForeignKey(key ForeignKey) string {
	return fmt.Sprintf("%s(%s)->%s(%s)", key.Name, strings.Join(key.Columns, ","), key.TargetTable, strings.Join(key.TargetColumns, ","))
}
