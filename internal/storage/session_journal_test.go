package storage

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func journalDirectory(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func writeJournalText(text string) func(io.Writer) error {
	return func(w io.Writer) error { _, err := io.WriteString(w, text); return err }
}

func TestSessionJournalDurablePrefixAndRecovery(t *testing.T) {
	root := journalDirectory(t)
	const initial = "first\n"
	prior, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText(initial))
	if err != nil || !ValidJournalCursor(prior.Cursor) {
		t.Fatal(prior, err)
	}
	if _, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText("replacement")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("exclusive creation: %v", err)
	}
	before, err := root.Stat(SessionJournal)
	if err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("stop after writing")
	if _, err := AppendSessionJournal(root, prior, func(w io.Writer) error {
		if _, err := io.WriteString(w, "unpublished content\npartial"); err != nil {
			return err
		}
		return interrupted
	}); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	var data bytes.Buffer
	restored, err := ReadSessionJournal(root, prior.Cursor, &data)
	if err != nil || data.String() != initial {
		t.Fatal("read past the published prefix", err)
	}
	next, err := AppendSessionJournal(root, restored, writeJournalText("second\n"))
	if err != nil || next.Cursor == prior.Cursor {
		t.Fatal(err)
	}
	after, err := root.Stat(SessionJournal)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("append replaced the original journal", err)
	}
	for _, p := range []struct{ cursor, expected string }{{prior.Cursor, initial}, {next.Cursor, initial + "second\n"}} {
		data.Reset()
		if _, err := ReadSessionJournal(root, p.cursor, &data); err != nil || data.String() != p.expected {
			t.Fatalf("unexpected data %q: %v", data.String(), err)
		}
	}
	same, err := AppendSessionJournal(root, next, nil)
	if err != nil || same.Cursor != next.Cursor {
		t.Fatal("unchanged position advanced", err)
	}
	if err := RemoveSessionJournal(root, next.Cursor); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(SessionJournal); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSessionJournalRefusesDamagedOrUnownedContent(t *testing.T) {
	root := journalDirectory(t)
	prior, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText("private"))
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{"", ":", "0:" + strings.Repeat("0", 64), "1:" + strings.Repeat("x", 64), "1:" + strings.Repeat("A", 64), "+7:" + strings.Repeat("0", 64), "0007:" + strings.Repeat("0", 64)} {
		if ValidJournalCursor(cursor) {
			t.Fatal("invalid cursor accepted", cursor)
		}
	}
	altered := prior
	altered.Cursor = "7:" + strings.Repeat("0", 64)
	if _, err := AppendSessionJournal(root, altered, writeJournalText("bad")); err == nil {
		t.Fatal("mutated cursor was trusted")
	}
	const foreign = "changed"
	if err := root.WriteFile(SessionJournal, []byte(foreign), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSessionJournal(root, prior.Cursor, io.Discard); err == nil {
		t.Fatal("changed content passed checksum")
	}
	if _, err := AppendSessionJournal(root, JournalPosition{Cursor: prior.Cursor}, writeJournalText("bad")); err == nil {
		t.Fatal("appended to damaged content")
	}
	if err := RemoveSessionJournal(root, prior.Cursor); err == nil {
		t.Fatal("deleted changed content")
	}
	if raw, err := root.ReadFile(SessionJournal); err != nil || string(raw) != foreign {
		t.Fatal("foreign content was modified", err)
	}
}

func TestSessionJournalDoesNotTruncateHardLinkedFiles(t *testing.T) {
	root := journalDirectory(t)
	before, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText("owned\n"))
	if err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(t.TempDir(), "archive")
	if err := os.Link(filepath.Join(root.Name(), SessionJournal), external); err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(external, []byte("owned\nreserved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendSessionJournal(root, before, writeJournalText("replacement\n")); err == nil {
		t.Fatal("wrote through a hard link")
	}
	if got, err := os.ReadFile(external); err != nil || string(got) != "owned\nreserved\n" {
		t.Fatal("hard-linked archive was changed", err)
	}
}

func TestSessionJournalCreationRollback(t *testing.T) {
	root := journalDirectory(t)
	if _, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText("")); err == nil {
		t.Fatal("empty journal accepted")
	}
	if _, err := root.Stat(SessionJournal); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("creation failure left an invalid journal", err)
	}
}

func TestSessionJournalRejectsSymlink(t *testing.T) {
	root := journalDirectory(t)
	first, err := AppendSessionJournal(root, JournalPosition{}, writeJournalText("owned"))
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(SessionJournal, "other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", filepath.Join(root.Name(), SessionJournal)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := ReadSessionJournal(root, first.Cursor, io.Discard); err == nil {
		t.Fatal("followed journal symlink")
	}
	if _, err := AppendSessionJournal(root, first, writeJournalText("bad")); err == nil {
		t.Fatal("wrote through journal symlink")
	}
	if err := RemoveSessionJournal(root, first.Cursor); err == nil {
		t.Fatal("removed a symlink")
	}
	if got, err := root.ReadFile("other"); err != nil || string(got) != "owned" {
		t.Fatal("symlink target was modified", err)
	}
}
