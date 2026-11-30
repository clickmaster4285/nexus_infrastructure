import type { Metadata } from "next";

import { AppProviders } from "@/components/providers/app-providers";
import "./globals.css";

export const metadata: Metadata = {
  title:"Nexus — Infrastructure Monitor",
  description: "Infrastructure health and performance at a glance.",
  icons: {
    icon: "/nexus-mark.svg",
    shortcut: "/nexus-mark.svg",
    apple: "/nexus-mark.svg",
  },
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <AppProviders>{children}</AppProviders>
      </body>
    </html>
  );
}
