import {
  isValidEmail,
  isValidSlug,
  isValidWebsite,
  slugError,
  slugify,
  suggestSlug,
  validateInviteForm,
  validateOrgForm,
} from './validation';

describe('frozen slug rule (1–63, start-with-letter)', () => {
  it('accepts typical slugs', () => {
    expect(isValidSlug('a')).toBe(true);
    expect(isValidSlug('acme')).toBe(true);
    expect(isValidSlug('acme-tutoring-42')).toBe(true);
    expect(isValidSlug('a'.repeat(63))).toBe(true);
  });

  it('rejects leading digits, uppercase, empties, and 64+ chars', () => {
    expect(isValidSlug('')).toBe(false);
    expect(isValidSlug('3mktg')).toBe(false);
    expect(isValidSlug('Acme')).toBe(false);
    expect(isValidSlug('acme_tutoring')).toBe(false);
    expect(isValidSlug('-acme')).toBe(false);
    expect(isValidSlug('acme-')).toBe(false);
    expect(isValidSlug('a'.repeat(64))).toBe(false);
  });

  it('explains violations for inline display', () => {
    expect(slugError('')).toMatch(/slug/i);
    expect(slugError('3mktg')).toMatch(/lowercase/i);
    expect(slugError('ok-slug')).toBeNull();
  });
});

describe('slugify / suggestSlug', () => {
  it('derives an editable suggestion from the org name', () => {
    expect(slugify('Acme Tutoring Co.')).toBe('acme-tutoring-co');
    expect(slugify('  3M Legal! ')).toBe('3m-legal');
  });

  it('suggests a valid alternative for taken slugs', () => {
    const suggestion = suggestSlug('acme');
    expect(isValidSlug(suggestion)).toBe(true);
    expect(suggestion.startsWith('acme-')).toBe(true);
  });
});

describe('validateOrgForm', () => {
  const valid = {
    name: 'Acme Tutoring Co.',
    slug: 'acme-tutoring',
    adminEmail: 'admin@acme.test',
    industry: 'Tutoring',
    timezone: 'America/New_York',
    currency: 'USD',
    website: 'https://acmetutoring.com',
  };

  it('passes a complete form', () => {
    expect(validateOrgForm(valid)).toEqual({});
  });

  it('requires name, slug, admin email, and the three selectors', () => {
    const errors = validateOrgForm({
      ...valid,
      name: ' ',
      slug: '9bad',
      adminEmail: 'not-an-email',
      industry: '',
      timezone: '',
      currency: '',
    });
    expect(errors.name).toBeDefined();
    expect(errors.slug).toBeDefined();
    expect(errors.adminEmail).toBeDefined();
    expect(errors.industry).toBeDefined();
    expect(errors.timezone).toBeDefined();
    expect(errors.currency).toBeDefined();
  });

  it('treats website as optional but validates the scheme', () => {
    expect(validateOrgForm({ ...valid, website: '' }).website).toBeUndefined();
    expect(
      validateOrgForm({ ...valid, website: 'ftp://x.test' }).website,
    ).toMatch(/http/i);
  });

  it('validates invite emails', () => {
    expect(validateInviteForm('provider@company.com')).toBeNull();
    expect(validateInviteForm('bad')).toMatch(/valid email/i);
  });

  it('validates website helper directly', () => {
    expect(isValidWebsite('')).toBe(true);
    expect(isValidWebsite('https://a.test')).toBe(true);
    expect(isValidEmail('a@b.co')).toBe(true);
    expect(isValidEmail('a@b')).toBe(false);
  });
});
