package main

// A copy of everything a group has, made at start and once a day
// after, with -backup DIR. Each day is a folder of its own,
// DIR/2026-12-19/, holding the log and what is kept beside it: the
// sign-in key, the passkeys and the secrets. The last fourteen days
// are kept. Papers go to DIR/files/, each once: they are named by
// their sha256 and never change.
//
// The log is written out from memory, under the store's lock, so a
// copy never ends in half an entry. A day's folder is made under
// another name and renamed when whole.
//
// A folder on the same disk is safe from a bad write or a deleted
// file, not from the disk itself. Put DIR on another disk, or copy it
// off the machine.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const keepDays = 14

// beside are the files kept next to the log, by their ending.
var beside = []string{".key", ".passkeys.json", ".secrets.json",
	".matrix.json", smsJournal, submissionsJournal}

var dayDir = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func backupDaily(s *Store, logPath, dir string) {
	for {
		if err := backup(s, logPath, dir, time.Now()); err != nil {
			log.Printf("backup: %v", err)
		}
		time.Sleep(24 * time.Hour)
	}
}

func backup(s *Store, logPath, dir string, now time.Time) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	day := now.Format("2006-01-02")
	tmp := filepath.Join(dir, "."+day+".ny")
	os.RemoveAll(tmp)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return err
	}
	name := filepath.Base(logPath)
	var b bytes.Buffer
	enc := json.NewEncoder(&b) // as open() writes the log
	s.Read(func(_ State, l []Entry) {
		for _, e := range l {
			enc.Encode(e)
		}
	})
	err := os.WriteFile(filepath.Join(tmp, name), b.Bytes(), 0o600)
	if err != nil {
		return err
	}
	for _, end := range beside {
		data, err := os.ReadFile(logPath + end)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = os.WriteFile(filepath.Join(tmp, name+end), data, 0o600)
		if err != nil {
			return err
		}
	}
	final := filepath.Join(dir, day)
	os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	err = copyPapers(logPath+".files", filepath.Join(dir, "files"))
	if err != nil {
		return err
	}
	return prune(dir)
}

// copyPapers copies the papers the backup does not have yet.
func copyPapers(from, to string) error {
	names, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, n := range names {
		if !n.Type().IsRegular() || n.Name()[0] == '.' {
			continue
		}
		src := filepath.Join(from, n.Name())
		dst := filepath.Join(to, n.Name())
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	out, err := os.OpenFile(to+".ny", flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(to+".ny", to)
}

// prune leaves the newest keepDays days.
func prune(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var days []string
	for _, e := range entries {
		if e.IsDir() && dayDir.MatchString(e.Name()) {
			days = append(days, e.Name())
		}
	}
	slices.Sort(days)
	for len(days) > keepDays {
		old := filepath.Join(dir, days[0])
		if err := os.RemoveAll(old); err != nil {
			return err
		}
		days = days[1:]
	}
	return nil
}
