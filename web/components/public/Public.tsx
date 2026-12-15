"use client";

import Landing from "./Landing";
import Stream from "./Feed";
import Reader, { GameView } from "./Reader";
import { Authors, Lookup, Messages } from "./Directory";
import ProfilePage from "./Profiles";
import Dress from "./Dress";
import { Empty, useReadingPosition } from "./Shared";

export default function Public({ path }: { path: string[] }) {
  useReadingPosition();
  const [route, id, section] = path;
  switch (route) {
    case "welcome":
      return <Landing />;
    case "discover":
    case "following":
    case "saved":
    case "edition":
    case "topic":
      return <Stream mode={route} />;
    case "authors":
      return <Authors />;
    case "p":
      if (id) return <Reader key={id} id={id} />;
      break;
    case "game":
      if (id) return <GameView id={id} />;
      break;
    case "u":
    case "world":
      if (id)
        return (
          <ProfilePage
            username={id}
            world={route === "world"}
            catalogue={section === "all"}
          />
        );
      break;
    case "profile":
      return <Dress />;
    case "inbox":
      return <Messages />;
    case "search":
      return <Lookup />;
  }
  return <Empty title="没有找到这个页面" />;
}
