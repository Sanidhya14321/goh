package tools

import "strings"

// fileRank is a personalized PageRank over files: file A links to file B
// for each distinct name A uses that B declares (the repo-map ranking of
// Aider, and graph localization as in RepoGraph and LocAgent). With a query,
// the walk restarts at files whose path matches it; otherwise uniformly.
// Names are matched lexically, so a common name links to every file that
// declares it; that only spreads rank, it never drops a file.
func fileRank(symbols []mapSymbol, idents map[string]map[string]bool, query string) map[string]float64 {
	defs := map[string][]string{}
	var nodes []string
	seen := map[string]bool{}
	for _, s := range symbols {
		if !seen[s.Path] {
			seen[s.Path] = true
			nodes = append(nodes, s.Path)
		}
		if len(defs[s.Name]) == 0 || defs[s.Name][len(defs[s.Name])-1] != s.Path {
			defs[s.Name] = append(defs[s.Name], s.Path)
		}
	}
	n := len(nodes)
	if n == 0 {
		return nil
	}
	out := map[string]map[string]float64{} // from -> to -> weight
	for _, from := range nodes {
		for id := range idents[from] {
			for _, to := range defs[id] {
				if to != from {
					if out[from] == nil {
						out[from] = map[string]float64{}
					}
					out[from][to]++
				}
			}
		}
	}
	restart := map[string]float64{}
	for _, p := range nodes {
		if query != "" && strings.Contains(strings.ToLower(p), query) {
			restart[p] = 1
		}
	}
	if len(restart) == 0 {
		for _, p := range nodes {
			restart[p] = 1
		}
	}
	total := 0.0
	for _, w := range restart {
		total += w
	}
	for p := range restart {
		restart[p] /= total
	}
	const damping, rounds = 0.85, 30
	rank := map[string]float64{}
	for _, p := range nodes {
		rank[p] = 1 / float64(n)
	}
	for range rounds {
		next := map[string]float64{}
		dangling := 0.0
		for _, from := range nodes {
			sum := 0.0
			for _, w := range out[from] {
				sum += w
			}
			if sum == 0 {
				dangling += rank[from]
				continue
			}
			for to, w := range out[from] {
				next[to] += damping * rank[from] * w / sum
			}
		}
		for _, p := range nodes {
			next[p] += (1 - damping + damping*dangling) * restart[p]
		}
		rank = next
	}
	return rank
}
