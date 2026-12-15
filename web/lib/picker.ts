export type Choice = {
  name: string;
  minutes?: number;
  mood?: "放松" | "冒险";
  appId?: number;
};

// Read only recognized trailing tags. Middle dots in a title stay intact.
export function parseChoices(body: string): Choice[] {
  const choices: Choice[] = [];
  for (const line of body.split(/\r?\n/)) {
    const choice: Choice = { name: line.trim() };
    if (!choice.name) continue;
    for (let i = 0; i < 2; i++) {
      const split = choice.name.lastIndexOf("·");
      if (split <= 0) break;
      const tag = choice.name.slice(split + 1).trim();
      if ((tag === "放松" || tag === "冒险") && !choice.mood) choice.mood = tag;
      else {
        const time = /^([1-9]\d*)\s*分钟$/.exec(tag);
        if (!time || choice.minutes || !Number.isSafeInteger(Number(time[1])))
          break;
        choice.minutes = Number(time[1]);
      }
      choice.name = choice.name.slice(0, split).trimEnd();
    }
    choices.push(choice);
  }
  return choices;
}

export function filterChoices(
  choices: Choice[],
  options: { minutes?: number; mood?: string; query?: string } = {},
): Choice[] {
  const term = options.query?.trim().toLowerCase();
  return choices.filter(
    (choice) =>
      (!options.minutes ||
        (choice.minutes !== undefined && choice.minutes <= options.minutes)) &&
      (!options.mood || choice.mood === options.mood) &&
      (!term || choice.name.toLowerCase().includes(term)),
  );
}

// A library is local to this view. Only one unambiguous author entry with
// exactly the same name can contribute tags. Steam IDs always come from Steam.
export function withLibraryTags(
  games: { name: string; appId: number }[],
  choices: Choice[],
): Choice[] {
  const byName = new Map<string, Choice | null>();
  for (const entry of choices)
    byName.set(entry.name, byName.has(entry.name) ? null : entry);
  return games.map(({ name, appId }) => {
    const tags = byName.get(name);
    const game: Choice = { name, appId };
    if (tags?.minutes) game.minutes = tags.minutes;
    if (tags?.mood) game.mood = tags.mood;
    return game;
  });
}
