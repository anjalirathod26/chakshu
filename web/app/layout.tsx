import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'Chakshu • Next.js AI Agent Observability',
  description: 'A guardian eye and telemetry dashboard for AI agents',
  icons: {
    icon: '/icon.svg',
    shortcut: '/icon.svg',
    apple: '/icon.svg',
  },
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
