// GET /api/feed?mode=discover|following|saved|edition|topic&kind=note|album|audio|interactive|showcase&page=1 → Feed
// GET /api/authors?q=&page=1&following=1 → Page<Author>
// GET /api/search?q=&page=1 → Search
// GET /api/games/{appId}?page=1 → GamePage
// GET /api/posts/{id}?page=1 → Detail (page selects comments)
// GET /api/users/{username}?page=1&kind=note|album|audio|interactive|showcase|repost|original → Profile
// GET /api/world/{username}?page=1 → Profile (private preview available to owner)
// GET /api/profile → ProfileEditor
// GET /api/inbox?kind=like|follow|comment|repost|remix&page=1 → Inbox
// Optional query parameters. All pages start at 1.
// POST /api/posts/{id}/like|save|repost {version,enabled}
// POST /api/posts/{id}/remix {version} → {id:string} private note
// POST /api/posts/{id}/unpublish {version}
// POST /api/posts/{id}/comments {version,body}
// POST /api/posts/{id}/comments/{commentId}/delete {}
// POST /api/users/{username}/follow {enabled}
// POST /api/inbox/read {id:string} (empty id marks all)
// POST /api/profile ProfileUpdate
// POST /api/profile/share {revision,enabled,confirm:true}
// Unless specified, mutations return {ok:true}. Refresh the relevant page.

export type Page<T> = { items: T[]; more: boolean };
export type Kind = "note" | "album" | "audio" | "interactive" | "showcase";
export type Theme = "sea" | "print" | "tools" | "night" | "fern" | "peach";
export interface Account {
  username: string;
  displayName: string;
  isBot: boolean;
}
export interface Identity extends Account {
  mine: boolean;
}
export interface Author extends Identity {
  bio: string;
  worldTheme: Theme;
  followers: number;
  following: number;
  followed: boolean;
  works: number;
}
export interface Game {
  appId: number;
  name: string;
  playtimeMinutes?: number;
  review?: string;
}
export interface Post {
  id: string;
  version: number;
  sourceId?: string;
  source?: string;
  credit?: string;
  author: Author;
  kind: Kind;
  title: string;
  body: string;
  description: string;
  publishedAt: string;
  media: string[];
  games: Game[];
  demo: boolean;
  topic: boolean;
  liked: boolean;
  likes: number;
  saved: boolean;
  comments: number;
  reposted: boolean;
  reposts: number;
  allowRepost: boolean;
  allowRemix: boolean;
  reposter?: Identity;
}
export interface Feed extends Page<Post> {
  topicAuthors: number;
  topicWorks: number;
}
export interface Search {
  posts: Page<Post>;
  authors: Page<Author>;
  games: Page<Game>;
}
export interface GamePage {
  game: Game;
  posts: Page<Post>;
}
export interface Comment {
  id: string;
  author: Identity;
  body: string;
  createdAt: string;
  canDelete: boolean;
}
export interface Detail {
  post: Post;
  comments: Page<Comment>;
}
export interface Settings {
  displayName: string;
  bio: string;
  worldIntro: string;
  worldTheme: Theme;
  worldOrder: "recent" | "writing" | "games";
}
export interface Profile extends Author, Settings {
  revision: number;
  worldEnabled: boolean;
  manual: boolean;
  posts: Page<Post>;
}
export interface ProfileEditor {
  profile: Profile;
  draft?: Settings;
  choices: Post[];
  picks: string[] | null;
}
export interface ProfileUpdate extends Settings {
  revision: number;
  picks: string[] | null;
  confirm: true;
}
export interface Notice {
  id: string;
  kind: "comment" | "follow" | "like" | "repost" | "remix";
  actor: Identity;
  createdAt: string;
  read: boolean;
  postId: string;
  title: string;
  body: string;
}
export interface Inbox extends Page<Notice> {
  unread: number;
}
export interface Publication {
  sourceId: string;
  sourceRevision: string;
  id: string;
  version: number;
  active: boolean;
  allowRepost: boolean;
  allowRemix: boolean;
  topic: boolean;
  kind: Kind;
  description: string;
  attachments: string[];
}
