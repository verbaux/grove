// Package ports deterministically maps worktree aliases to TCP ports.
package ports

import (
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
)

// ForAlias returns a deterministic port for alias in [min, max].
func ForAlias(alias string, min, max int) int {
	h := fnv.New32a()
	h.Write([]byte(alias))
	span := max - min + 1
	return min + int(h.Sum32()%uint32(span))
}

// Allocate returns a port for alias within [min, max], avoiding any port in used.
// Starts from ForAlias(alias) and linearly probes forward, wrapping around.
// Returns error if range is invalid or fully occupied.
func Allocate(alias string, min, max int, used map[int]bool) (int, error) {
	if min <= 0 || max <= 0 || min > max {
		return 0, errors.New("invalid port range")
	}
	span := max - min + 1
	start := ForAlias(alias, min, max)
	for i := 0; i < span; i++ {
		p := min + ((start-min)+i)%span
		if !used[p] {
			return p, nil
		}
	}
	return 0, errors.New("no free ports in range")
}

// AllocateSet returns a primary port for alias and one port for each name in
// names, all within [min, max] and distinct from each other and from used.
// A named port starts probing from the hash of alias + "/" + name. Names are
// allocated in the order given. used is not modified.
func AllocateSet(alias string, names []string, min, max int, used map[int]bool) (int, map[string]int, error) {
	taken := maps.Clone(used)
	if taken == nil {
		taken = map[int]bool{}
	}
	primary, err := Allocate(alias, min, max, taken)
	if err != nil {
		return 0, nil, err
	}
	taken[primary] = true
	if len(names) == 0 {
		return primary, nil, nil
	}
	named := make(map[string]int, len(names))
	for _, name := range names {
		p, err := Allocate(alias+"/"+name, min, max, taken)
		if err != nil {
			return 0, nil, fmt.Errorf("port %q: %w", name, err)
		}
		taken[p] = true
		named[name] = p
	}
	return primary, named, nil
}
