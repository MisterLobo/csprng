import { slugKeys } from '@/lib/query/keys/slug';

describe('slug query keys (TKT-168)', () => {
  it('contains only the normalized public slug', () => {
    const key = slugKeys.available('acme-tutoring');
    expect(key).toEqual(['slug', 'available', 'acme-tutoring']);
  });

  it('does not embed credentials/email/subject/raw natural language', () => {
    const key = slugKeys.available('acme-tutoring');
    const joined = JSON.stringify(key).toLowerCase();
    expect(joined).not.toMatch(/password|token|secret|email|subject|@/);
  });
});
