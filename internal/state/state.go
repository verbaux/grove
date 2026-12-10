package state

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const stateDir = ".grove"
const fileName = "state.json"

const defaultLockTimeout = 10 * time.Second

// WorktreeEntry source values record which command created a PR worktree so
// grove prune --reviews skips worktrees created with grove create --pr.
const (
	SourceCreate = "create"
	SourceReview = "review"
)

// WorktreeEntry holds info about one grove-managed worktree.
type WorktreeEntry struct {
	Branch string `json:"branch"`
	Path   string `json:"path"`
	Port   int    `json:"port,omitempty"`
	// Ports holds the extra named ports from the config's "ports" key.
	// Entries saved before that key existed have none.
	Ports      map[string]int `json:"ports,omitempty"`
	Protected  bool           `json:"protected,omitempty"`
	Detached   bool           `json:"detached,omitempty"`
	Note       string         `json:"note,omitempty"`
	PR         int            `json:"pr,omitempty"`
	Source     string         `json:"source,omitempty"`
	ConfigHash string         `json:"configHash,omitempty"`
	Created    time.Time      `json:"created"`
}

// State is the top-level structure of .grove/state.json.
// The map key is the alias (e.g. "auth").
type State struct {
	Worktrees map[string]WorktreeEntry `json:"worktrees"`
}

// Load reads .grove/state.json from dir.
// If the file doesn't exist, returns an empty state (not an error).
// This is different from config.Load — missing state is normal (no worktrees yet).
func Load(dir string) (State, error) {
	path := filepath.Join(dir, stateDir, fileName)

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{Worktrees: map[string]WorktreeEntry{}}, nil
		}
		return State{}, err
	}

	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, errors.New(".grove/state.json is not valid JSON: " + err.Error())
	}

	// Ensure map is initialized even if JSON had "worktrees": null
	if s.Worktrees == nil {
		s.Worktrees = map[string]WorktreeEntry{}
	}

	return s, nil
}

// Save writes state to .grove/state.json, creating the .grove directory if needed.
// Uses an atomic write (temp file + rename) so a concurrent reader never sees a partial file.
func Save(dir string, s State) error {
	dirPath := filepath.Join(dir, stateDir)

	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	// Write to a temp file in the same directory, then rename into place.
	// os.Rename is atomic on the same filesystem, so readers always see a complete file.
	tmp, err := os.CreateTemp(dirPath, "state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}

	if err := os.Rename(tmpName, filepath.Join(dirPath, fileName)); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// Update serializes a read-modify-write transaction for state.json across
// Grove processes. The callback receives the latest state after the lock is
// acquired. Returning an error from the callback leaves state.json unchanged.
func Update(dir string, mutate func(*State) error) error {
	return updateWithTimeout(dir, defaultLockTimeout, mutate)
}

func updateWithTimeout(dir string, timeout time.Duration, mutate func(*State) error) error {
	if mutate == nil {
		return errors.New("state update callback is nil")
	}

	dirPath := filepath.Join(dir, stateDir)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return err
	}

	lock, err := acquireLock(filepath.Join(dirPath, lockFileName), timeout)
	if err != nil {
		return err
	}
	defer lock.release()

	s, err := Load(dir)
	if err != nil {
		return err
	}
	if err := mutate(&s); err != nil {
		return err
	}
	return Save(dir, s)
}

// Add registers a new worktree alias. Returns an error if the alias is taken.
func (s *State) Add(alias, branch, path string, port int) error {
	return s.AddWithConfigHash(alias, branch, path, port, "", false)
}

// AddWithConfigHash registers a new worktree alias with the config hash and
// detached mode used during setup. Returns an error if the alias is taken.
func (s *State) AddWithConfigHash(alias, branch, path string, port int, configHash string, detached bool) error {
	if _, exists := s.Worktrees[alias]; exists {
		return errors.New("alias \"" + alias + "\" already exists")
	}

	s.Worktrees[alias] = WorktreeEntry{
		Branch:     branch,
		Path:       path,
		Port:       port,
		Detached:   detached,
		ConfigHash: configHash,
		Created:    time.Now(),
	}
	return nil
}

// Remove deletes a worktree alias. Returns an error if the alias doesn't exist.
func (s *State) Remove(alias string) error {
	if _, exists := s.Worktrees[alias]; !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}

	delete(s.Worktrees, alias)
	return nil
}

// Rename changes a worktree alias and path while preserving all other metadata.
// Returns an error if the source alias is missing or the destination is taken.
func (s *State) Rename(oldAlias, newAlias, newPath string) error {
	entry, exists := s.Worktrees[oldAlias]
	if !exists {
		return errors.New("alias \"" + oldAlias + "\" not found")
	}
	if oldAlias != newAlias {
		if _, exists := s.Worktrees[newAlias]; exists {
			return errors.New("alias \"" + newAlias + "\" already exists")
		}
	}

	entry.Path = newPath
	delete(s.Worktrees, oldAlias)
	s.Worktrees[newAlias] = entry
	return nil
}

func (s *State) SetProtected(alias string, protected bool) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.Protected = protected
	s.Worktrees[alias] = entry
	return nil
}

// SetDetached records whether setup that shares files with the main worktree
// should remain disabled for this worktree.
func (s *State) SetDetached(alias string, detached bool) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.Detached = detached
	s.Worktrees[alias] = entry
	return nil
}

// SetNote replaces the local note for a managed worktree. An empty note clears
// it and is omitted from state JSON.
func (s *State) SetNote(alias, note string) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.Note = note
	s.Worktrees[alias] = entry
	return nil
}

// SetPR records the pull request number associated with the worktree.
func (s *State) SetPR(alias string, pr int) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.PR = pr
	s.Worktrees[alias] = entry
	return nil
}

// SetSource records which command created the worktree (e.g. SourceCreate or
// SourceReview).
func (s *State) SetSource(alias, source string) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.Source = source
	s.Worktrees[alias] = entry
	return nil
}

// SetPorts records the extra named ports of a managed worktree.
func (s *State) SetPorts(alias string, ports map[string]int) error {
	entry, exists := s.Worktrees[alias]
	if !exists {
		return errors.New("alias \"" + alias + "\" not found")
	}
	entry.Ports = maps.Clone(ports)
	s.Worktrees[alias] = entry
	return nil
}

// AssignedPorts returns the primary port, when assigned, followed by the
// named ports in name order.
func (e WorktreeEntry) AssignedPorts() []int {
	var out []int
	if e.Port != 0 {
		out = append(out, e.Port)
	}
	for _, name := range slices.Sorted(maps.Keys(e.Ports)) {
		out = append(out, e.Ports[name])
	}
	return out
}

// Get looks up a worktree by alias.
// Returns the entry and true if found, zero value and false if not.
func (s *State) Get(alias string) (WorktreeEntry, bool) {
	entry, ok := s.Worktrees[alias]
	return entry, ok
}

// AliasExists checks if an alias is already taken.
func (s *State) AliasExists(alias string) bool {
	_, ok := s.Worktrees[alias]
	return ok
}
