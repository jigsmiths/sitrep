// Package snooze keeps the rows that the user hid until a later time.
package snooze

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/jigsmiths/sitrep/internal/attention"
)

const (
	folderMode = 0o700
	fileMode   = 0o600
)

// ErrNotSaved means the change holds in this run but is not in the file.
var ErrNotSaved = errors.New("the snoozes could not be saved")

type entry struct {
	Until     time.Time `json:"until"`
	Signature string    `json:"signature"`
}

type file struct {
	Rows map[string]entry `json:"rows"`
}

type Set struct {
	entries map[string]entry
	save    func(map[string]entry) error
}

func InMemory() *Set {
	return &Set{entries: map[string]entry{}, save: func(map[string]entry) error { return nil }}
}

// Empty starts without snoozes. Its first change replaces what is at path.
func Empty(path string) *Set {
	return &Set{entries: map[string]entry{}, save: func(entries map[string]entry) error { return writeAtomically(path, entries) }}
}

func DefaultPath() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "sitrep", "snoozed.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "sitrep", "snoozed.json"), nil
}

func Load(path string, now time.Time) (*Set, error) {
	set := Empty(path)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return nil, err
	}
	var kept file
	if err := json.Unmarshal(data, &kept); err != nil {
		return nil, fmt.Errorf("%s is not a list of snoozes: %w", path, err)
	}
	for id, e := range kept.Rows {
		if e.Until.After(now) {
			set.entries[id] = e
		}
	}
	return set, nil
}

func (s *Set) Until(row attention.Row, now time.Time) (time.Time, bool) {
	e, known := s.entries[row.ID()]
	if !known || !e.Until.After(now) || e.Signature != hashOfStateAndReasonsInEveryTab(row) {
		return time.Time{}, false
	}
	return e.Until, true
}

func (s *Set) Split(rows []attention.Row, now time.Time) (awake, snoozed []attention.Row) {
	for _, row := range rows {
		if _, asleep := s.Until(row, now); asleep {
			snoozed = append(snoozed, row)
		} else {
			awake = append(awake, row)
		}
	}
	return awake, snoozed
}

func (s *Set) Snooze(row attention.Row, until time.Time) error {
	s.entries[row.ID()] = entry{Until: until, Signature: hashOfStateAndReasonsInEveryTab(row)}
	return s.persist()
}

func (s *Set) Wake(row attention.Row) error {
	delete(s.entries, row.ID())
	return s.persist()
}

func (s *Set) persist() error {
	if err := s.save(s.entries); err != nil {
		return fmt.Errorf("%w: %w", ErrNotSaved, err)
	}
	return nil
}

// A hash keeps the text of a comment or a status out of the file.
func hashOfStateAndReasonsInEveryTab(row attention.Row) string {
	sum := sha256.Sum256([]byte(row.StateAndReasonsInEveryTab()))
	return hex.EncodeToString(sum[:])
}

func writeAtomically(path string, entries map[string]entry) error {
	data, err := json.MarshalIndent(file{Rows: maps.Clone(entries)}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, folderMode); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = temp.Write(append(data, '\n'))
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(temp.Name(), fileMode)
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(temp.Name())
	}
	return err
}
