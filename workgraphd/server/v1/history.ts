// Select saved evidence locally. Only the planner interprets the request.
// Matching words help locate older passages when the conversation no longer
// fits. This does not start another model call or store a second transcript.
const words = new Intl.Segmenter(undefined, { granularity: "word" });
export function terms(query: string) {
  const found = new Set<string>();
  for (const { segment, isWordLike } of words.segment(query.toLowerCase())) {
    if (isWordLike && segment.length >= 3) found.add(segment);
  }
  return [...found].sort((a, b) => b.length - a.length).slice(0, 24);
}

// Preserve the start and conclusion of long reports. If possible, include
// the passage about the topic the operator just named.
export function excerpt(value: string, limit: number, keys: string[]) {
  if (value.length <= limit) return value;
  const gap = "\n[…]\n";
  const width = Math.floor((limit - 2 * gap.length) / 3);
  const lower = value.toLowerCase();
  for (const key of keys) {
    const hit = lower.indexOf(key, width);
    if (hit < 0 || hit >= value.length - width) continue;
    const start = Math.max(
      width,
      Math.min(hit - Math.floor(width / 2), value.length - 2 * width),
    );
    return (
      value.slice(0, width) +
      gap +
      value.slice(start, start + width) +
      gap +
      value.slice(-width)
    );
  }
  return value.slice(0, 2 * width) + gap + value.slice(-width);
}

// Inputs arrive newest first, including SQLite cursors. Keep recent turns,
// then the opening exchange and the strongest matches that fit. Return them
// in conversation order. A display without a query gets a contiguous tail.
export function selectHistory<T>(
  items: Iterable<T>,
  budget: number,
  keys?: string[],
) {
  type Entry = { item: T; position: number; size: number; score: number };
  const selected: Entry[] = [],
    candidates: Entry[] = [];
  const rank = (a: Entry, b: Entry) =>
    b.score - a.score || a.position - b.position;
  let position = 0,
    remaining = budget - 2,
    held = 0;
  let opening: Entry | undefined;
  for (const item of items) {
    const json = JSON.stringify(item);
    const entry = {
      item,
      position: position++,
      size: json.length + 1,
      score: 0,
    };
    if (
      !opening &&
      (!keys || !selected.length || remaining - entry.size >= budget / 2) &&
      entry.size <= remaining
    ) {
      remaining -= entry.size;
      selected.push(entry);
      continue;
    }
    if (!keys) break;
    if (opening) {
      held += opening.size;
      candidates.push(opening);
      // Bound memory even for a very long thread of short replies.
      if (held > budget * 2) {
        candidates.sort(rank);
        while (held > budget) held -= candidates.pop()!.size;
      }
    }
    const lower = json.toLowerCase();
    for (const key of keys) if (lower.includes(key)) entry.score += key.length;
    opening = entry;
  }
  if (opening) {
    candidates.sort(rank);
    candidates.unshift(opening);
    for (const entry of candidates) {
      if (entry.size > remaining) continue;
      selected.push(entry);
      remaining -= entry.size;
    }
  }
  return selected.sort((a, b) => b.position - a.position).map((e) => e.item);
}
