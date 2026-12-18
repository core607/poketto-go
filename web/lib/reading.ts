import type { Post } from "./community";

export function sharedGames(post: Post, other: Post) {
  return post.games.filter((game) =>
    other.games.some((g) => g.appId === game.appId),
  );
}

export function nextReads(
  post: Post,
  seen: string[],
  originals: Post[],
  related: Post[],
) {
  const skip = new Set([post.id, ...seen]);
  const author: Post[] = [];
  const shared: Post[] = [];
  const others: Post[] = [];
  for (const candidate of [...originals, ...related]) {
    if (skip.has(candidate.id)) continue;
    skip.add(candidate.id);
    if (candidate.author.username === post.author.username)
      author.push(candidate);
    else if (shared.length < 4 && sharedGames(post, candidate).length)
      shared.push(candidate);
    else others.push(candidate);
  }
  return { shared, others: [...author, ...others].slice(0, 3) };
}
