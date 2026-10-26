// Feature-local typed query keys. Only the normalized public slug may appear
// in the availability key. Future tenant keys require a server-established
// opaque tenant scope (never email/subject/credentials/raw natural language).
export const slugKeys = {
  all: ['slug'] as const,
  available: (slug: string) => ['slug', 'available', slug] as const,
};
