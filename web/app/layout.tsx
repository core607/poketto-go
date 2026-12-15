import type { Metadata } from "next";
import type { ReactNode } from "react";
import "../styles/ui.css";
import "../styles/work.css";
import "../styles/scene.css";
import "../styles/sky.css";
import "../styles/system.css";
import "../styles/community.css";
import "../styles/landing.css";
import "../styles/settings.css";
import "../styles/steam.css";
import "../styles/app.css";
import "../styles/studio.css";
import "../styles/library.css";
import AppProvider from "@/components/AppProvider";
export const metadata: Metadata = {
  title: { default: "Poketto", template: "%s · Poketto" },
  description: "发现有趣的创作者，分享笔记、相册和游戏展柜。",
};
export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="zh-CN">
      <body>
        <AppProvider>{children}</AppProvider>
      </body>
    </html>
  );
}
