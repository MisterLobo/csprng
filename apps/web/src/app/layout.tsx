import './global.css';
import { ThemeProviderClient } from '../components/ThemeToggle';
import { NavMenu } from '../components/NavMenu';
import { QueryProvider } from '../components/QueryProvider';

export const metadata = {
  title: 'CSPRNG',
  description: 'Privacy-first search and discovery platform',
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en" suppressHydrationWarning>
      <body>
        <ThemeProviderClient
          defaultTheme="dark"
          attribute="class"
          enableSystem={false}
        >
          <QueryProvider>
            <NavMenu />
            {children}
          </QueryProvider>
        </ThemeProviderClient>
      </body>
    </html>
  );
}
