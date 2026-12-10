package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// sessionParts returns the paths, relative to a location root, that make up
// one session. The transcript comes first. The list is fixed: nothing else
// in a project folder (memory/, other sessions) can ever be part of it.
func sessionParts(enc, id string) ([]string, error) {
	if !isUUID(id) {
		return nil, fmt.Errorf("ogiltigt sessions-id %q", id)
	}
	if !validEnc(enc) {
		return nil, fmt.Errorf("ogiltig projektmapp %q", enc)
	}
	return []string{
		filepath.Join("projects", enc, id+".jsonl"),
		filepath.Join("projects", enc, id), // custom-title.json, subagents/, tool-results/
		filepath.Join("file-history", id),
		filepath.Join("session-env", id),
	}, nil
}

// validEnc accepts a single, ordinary folder name.
func validEnc(enc string) bool {
	return enc != "" && enc != "." && enc != ".." && !strings.ContainsAny(enc, `/\`+"\x00")
}

// errOtherFS is returned instead of copying across file systems: every
// move is a rename, so it is either done or not done.
var errOtherFS = errors.New("papperskorgen eller arkivet ligger på ett annat filsystem än Claude Code-katalogen; flytta $XDG_DATA_HOME så att de delar filsystem")

// moveSession moves every part of s from its location to dst, keeping the
// relative paths. It never overwrites anything: if the transcript already
// exists at the destination, or a side part does and is not an empty
// folder, nothing is moved. Side parts move first and the transcript last,
// so the session changes location in one step, and if any step fails the
// parts already moved are put back. The transcript gets mtime now: the
// trash counts its 30 days from it, and a restored session must not look
// old to Claude Code's cleanup, so on a restore it is set before the move.
func moveSession(p paths, s *Session, dst location, now time.Time) error {
	if s.Loc == dst {
		return errors.New("sessionen ligger redan där")
	}
	parts, err := sessionParts(s.Enc, s.ID)
	if err != nil {
		return err
	}
	srcRoot, dstRoot := p.root(s.Loc), p.root(dst)
	// file-history/<id> and session-env/<id> are shared by every copy of
	// an id, so a session whose id appears in two project folders is left
	// for a person to sort out.
	if dups, _ := filepath.Glob(filepath.Join(srcRoot, "projects", "*", s.ID+".jsonl")); len(dups) > 1 {
		return fmt.Errorf("sessions-id %s finns i %d projektmappar; flytta den för hand", s.ID, len(dups))
	}

	type step struct{ from, to string }
	var plan []step
	for i, rel := range parts {
		from, to := filepath.Join(srcRoot, rel), filepath.Join(dstRoot, rel)
		if !within(srcRoot, from) || !within(dstRoot, to) {
			return fmt.Errorf("otillåten sökväg %s", rel)
		}
		if _, err := os.Lstat(from); err != nil {
			if errors.Is(err, fs.ErrNotExist) && i > 0 {
				continue // side parts are optional
			}
			return err
		}
		if _, err := os.Lstat(to); err == nil {
			if i == 0 || !removeEmptyDir(to) {
				return fmt.Errorf("finns redan: %s", to)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		plan = append(plan, step{from, to})
	}
	// The transcript is plan[0]; move it last so the session only changes
	// location once everything else is in place.
	plan = append(plan[1:], plan[0])
	transcript := plan[len(plan)-1]
	if dst == locActive {
		if err := os.Chtimes(transcript.from, now, now); err != nil {
			return err
		}
	}

	var done []step
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			_ = movePath(done[i].to, done[i].from)
		}
	}
	for _, st := range plan {
		if err := movePath(st.from, st.to); err != nil {
			rollback()
			return err
		}
		done = append(done, st)
	}
	if dst != locActive {
		if err := os.Chtimes(transcript.to, now, now); err != nil {
			// Without a fresh mtime a trashed session could be purged at once.
			rollback()
			return err
		}
	}
	for _, st := range done[:len(done)-1] {
		_ = os.Chtimes(st.to, now, now)
	}
	if s.Loc != locActive {
		// Tidy the archive or trash; never touch Claude Code's own folders.
		_ = os.Remove(filepath.Join(srcRoot, "projects", s.Enc))
	}
	return nil
}

// removeEmptyDir removes path if it is an empty directory and reports
// whether it did. Claude Code sometimes leaves empty session-env folders.
func removeEmptyDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	return os.Remove(path) == nil // fails unless empty
}

// movePath renames from to to, creating parent folders, and never
// replaces anything that exists at to.
func movePath(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return renameNoReplace(from, to)
}

// deleteTrashed deletes a trashed session for good. It refuses anything
// that is not in the trash.
func deleteTrashed(p paths, s *Session) error {
	if s.Loc != locTrash {
		return errors.New("bara sessioner i papperskorgen kan raderas")
	}
	if err := removeTrashParts(p, s.Enc, s.ID); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(p.root(locTrash), "projects", s.Enc)) // only if empty
	return nil
}

// removeTrashParts removes every part of a trashed session and never
// anything outside the trash folder. The transcript goes last, and stays
// if a side part could not be removed, so the session is still listed and
// the delete can be tried again.
func removeTrashParts(p paths, enc, id string) error {
	parts, err := sessionParts(enc, id)
	if err != nil {
		return err
	}
	root := p.root(locTrash)
	for i := len(parts) - 1; i >= 0; i-- {
		path := filepath.Join(root, parts[i])
		if !within(root, path) {
			return fmt.Errorf("otillåten sökväg %s", parts[i])
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

// purgeTrash deletes, for good, the sessions that were moved to the trash
// more than maxAge ago, judged by the transcript's mtime (set when it was
// trashed). It only ever deletes session parts inside the trash folder.
func purgeTrash(p paths, maxAge time.Duration, now time.Time) (int, error) {
	root := p.root(locTrash)
	projects := filepath.Join(root, "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	purged := 0
	var errs []error
	for _, d := range dirs {
		if !d.IsDir() || !validEnc(d.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(projects, d.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".jsonl")
			if !ok || !isUUID(id) || !f.Type().IsRegular() {
				continue
			}
			info, err := f.Info()
			if err != nil || now.Sub(info.ModTime()) <= maxAge {
				continue
			}
			if err := removeTrashParts(p, d.Name(), id); err != nil {
				errs = append(errs, err)
				continue
			}
			purged++
		}
		_ = os.Remove(filepath.Join(projects, d.Name())) // only if empty
	}
	return purged, errors.Join(errs...)
}
