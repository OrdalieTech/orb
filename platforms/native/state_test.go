package native

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent/config"
	"github.com/gofrs/flock"
)

// Orbs starting together on a new machine (the Android app's core and its Mitosis, three `orb
// mitosis start` at once) find the database unmigrated together: one migrates, the others wait for
// it and open the same database instead of failing.
func TestOpenWaitsForAnotherOrbsMigration(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	path, err := Path(agentDir)
	if err != nil {
		t.Fatal(err)
	}
	// The other Orb is still migrating: it holds the lock and the database is not marked done.
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(path + ".migration.lock")
	if ok, err := lock.TryLock(); !ok || err != nil {
		t.Fatal("lock:", ok, err)
	}
	opened := make(chan error, 1)
	go func() {
		state, err := Open(t.Context(), agentDir, true, nil)
		if err == nil {
			err = state.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		t.Fatalf("opened while another Orb migrates: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	_ = lock.Close()
	select {
	case err := <-opened:
		if err != nil {
			t.Fatalf("after the other migration: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting after the other migration ended")
	}
}

// A database another Orb is creating can read as half made (its application id not yet set, its
// version already): an Orb opening it then waits for that Orb's migration and looks again.
func TestOpenLooksAgainAtADatabaseBeingCreated(t *testing.T) {
	root := t.TempDir()
	agentDir := filepath.Join(root, "agent")
	t.Setenv(config.EnvAgentDir, agentDir)
	t.Setenv("ORB_STATE_HOME", filepath.Join(root, "state"))
	state, err := Open(t.Context(), agentDir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = state.Close()
	path, err := Path(agentDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var id int
	if err := db.QueryRow("PRAGMA application_id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	pragma := func(id int) {
		t.Helper()
		if _, err := db.Exec(fmt.Sprintf("PRAGMA application_id=%d", id)); err != nil {
			t.Fatal(err)
		}
	}
	lock := flock.New(path + ".migration.lock")
	if ok, err := lock.TryLock(); !ok || err != nil {
		t.Fatal("lock:", ok, err)
	}
	pragma(0)
	opened := make(chan error, 1)
	go func() {
		state, err := Open(t.Context(), agentDir, true, nil)
		if err == nil {
			err = state.Close()
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		t.Fatalf("read a database being created: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	pragma(id)
	_ = lock.Close()
	select {
	case err := <-opened:
		if err != nil {
			t.Fatalf("after the other Orb made it: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting after the other Orb made the database")
	}
}
