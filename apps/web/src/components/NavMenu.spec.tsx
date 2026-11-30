import { render, waitFor } from '@testing-library/react';
import { NavMenu } from './NavMenu';

// Mock next/navigation
const mockPush = jest.fn();
const mockRefresh = jest.fn();
jest.mock('next/navigation', () => ({
  usePathname: () => '/',
  useRouter: () => ({ push: mockPush, refresh: mockRefresh }),
}));

// Mock next/link — forward all props (aria-current, className, etc.)
jest.mock('next/link', () => ({
  __esModule: true,
  default: (props: React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a {...props} />
  ),
}));

// Mock ThemeToggle
jest.mock('./ThemeToggle', () => ({
  ThemeToggle: () => <button type="button">Theme</button>,
}));

// Mock token-store
const mockGetCachedToken = jest.fn();
const mockSetCachedToken = jest.fn();
jest.mock('@/lib/token-store', () => ({
  getCachedToken: () => mockGetCachedToken(),
  setCachedToken: (t: string | null) => mockSetCachedToken(t),
}));

// Mock auth API
const mockAuthLogout = jest.fn();
jest.mock('@/lib/auth/api', () => ({
  authApi: {
    authLogout: () => mockAuthLogout(),
  },
}));

// Mock fetch for session rehydration
const mockFetch = jest.fn();
global.fetch = mockFetch;

describe('NavMenu', () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGetCachedToken.mockReturnValue(null);
    mockFetch.mockResolvedValue({ ok: false });
  });

  describe('unauthenticated', () => {
    it('renders the brand logo', () => {
      const { container } = render(<NavMenu />);
      expect(container.textContent).toContain('csprng');
    });

    it('shows public links', () => {
      const { container } = render(<NavMenu />);
      const links = container.querySelectorAll('a');
      const linkTexts = Array.from(links).map((a) => a.textContent);
      expect(linkTexts).toContain('Home');
      expect(linkTexts).toContain('Bookings');
    });

    it('does NOT show authenticated-only links', () => {
      const { container } = render(<NavMenu />);
      const links = container.querySelectorAll('a');
      const linkTexts = Array.from(links).map((a) => a.textContent);
      expect(linkTexts).not.toContain('Dashboard');
      expect(linkTexts).not.toContain('Onboarding');
    });

    it('shows Sign in and Get started buttons', () => {
      const { container } = render(<NavMenu />);
      const links = container.querySelectorAll('a');
      const linkTexts = Array.from(links).map((a) => a.textContent);
      expect(linkTexts).toContain('Sign in');
      expect(linkTexts).toContain('Get started');
    });

    it('does NOT show Sign out button', () => {
      const { container } = render(<NavMenu />);
      expect(container.textContent).not.toContain('Sign out');
    });

    it('has a hamburger button for mobile', () => {
      const { container } = render(<NavMenu />);
      const buttons = Array.from(container.querySelectorAll('button'));
      const hamburger = buttons.find((b) =>
        b.getAttribute('aria-label')?.includes('navigation menu'),
      );
      expect(hamburger).toBeDefined();
    });

    it('renders the theme toggle', () => {
      const { container } = render(<NavMenu />);
      expect(container.textContent).toContain('Theme');
    });
  });

  describe('authenticated', () => {
    beforeEach(() => {
      mockGetCachedToken.mockReturnValue('mock-jwt-token');
    });

    it('shows authenticated links', () => {
      const { container } = render(<NavMenu />);
      const links = container.querySelectorAll('a');
      const linkTexts = Array.from(links).map((a) => a.textContent);
      expect(linkTexts).toContain('Home');
      expect(linkTexts).toContain('Dashboard');
      expect(linkTexts).toContain('Onboarding');
      expect(linkTexts).toContain('Bookings');
    });

    it('shows Sign out button', () => {
      const { container } = render(<NavMenu />);
      expect(container.textContent).toContain('Sign out');
    });

    it('does NOT show Sign in or Get started', () => {
      const { container } = render(<NavMenu />);
      const links = container.querySelectorAll('a');
      const linkTexts = Array.from(links).map((a) => a.textContent);
      expect(linkTexts).not.toContain('Sign in');
      expect(linkTexts).not.toContain('Get started');
    });

    it('marks the active link with aria-current', async () => {
      const { container } = render(<NavMenu />);
      await waitFor(() => {
        const homeLink = Array.from(container.querySelectorAll('a')).find(
          (a) =>
            a.textContent === 'Home' &&
            a.getAttribute('aria-current') === 'page',
        );
        expect(homeLink).toBeDefined();
      });
    });
  });

  it('uses the /bookings href in public and authenticated navs', () => {
    // Public nav state (no cached token).
    mockGetCachedToken.mockReturnValue(null);
    const { container: publicContainer } = render(<NavMenu />);
    const publicBookingsLink = Array.from(
      publicContainer.querySelectorAll('a'),
    ).find((a) => a.textContent === 'Bookings');
    expect(publicBookingsLink?.getAttribute('href')).toBe('/bookings');

    // Authenticated nav state (cached token present).
    mockGetCachedToken.mockReturnValue('mock-jwt-token');
    const { container: authContainer } = render(<NavMenu />);
    const authBookingsLink = Array.from(
      authContainer.querySelectorAll('a'),
    ).find((a) => a.textContent === 'Bookings');
    expect(authBookingsLink?.getAttribute('href')).toBe('/bookings');
  });
});
