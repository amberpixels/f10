import uFuzzy from "@leeoniya/ufuzzy";

// Unlimited insertions between a term's letters, across path characters, so
// `labapi` finds cli/internal/lab/api.go the way a code editor's palette does.
const uf = new uFuzzy({ intraIns: Infinity, intraChars: "[a-z\\d./_-]" });

export interface Ranked {
  path: string;
  /** Matched character ranges, as [start, end) pairs flattened. */
  ranges: number[];
}

/** rank orders paths by how well they match query, best first, at most limit. */
export function rank(paths: string[], query: string, limit = 50): Ranked[] {
  if (!query.trim()) return paths.slice(0, limit).map((path) => ({ path, ranges: [] }));
  const [idxs, info] = uf.search(paths, query, 0, 1e4);
  if (info?.idx) {
    // the tightest match first, then the shorter path, so api.go comes
    // before api_test.go
    const order = info.idx.map((_, i) => i);
    order.sort(
      (a, b) =>
        info.intraIns[a] - info.intraIns[b] ||
        info.interIns[a] - info.interIns[b] ||
        paths[info.idx[a]].length - paths[info.idx[b]].length,
    );
    return order.slice(0, limit).map((i) => ({ path: paths[info.idx[i]], ranges: info.ranges[i] }));
  }
  // past the info threshold uFuzzy returns matches unranked
  return (idxs ?? []).slice(0, limit).map((i) => ({ path: paths[i], ranges: [] }));
}

/** parts splits a path into plain and matched pieces for rendering. */
export function parts(path: string, ranges: number[]): { text: string; hit: boolean }[] {
  const out: { text: string; hit: boolean }[] = [];
  let at = 0;
  for (let i = 0; i < ranges.length; i += 2) {
    if (ranges[i] > at) out.push({ text: path.slice(at, ranges[i]), hit: false });
    out.push({ text: path.slice(ranges[i], ranges[i + 1]), hit: true });
    at = ranges[i + 1];
  }
  if (at < path.length) out.push({ text: path.slice(at), hit: false });
  return out;
}
