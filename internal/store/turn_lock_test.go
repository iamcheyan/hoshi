package store

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSessionTurnLock(t *testing.T) {
	if path := os.Getenv("HOSHI_TEST_BUSY_PI_PATH"); path != "" {
		session, err := OpenPiPath(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (Store{Enabled: true}).TrySessionTurn(session); !errors.Is(err, ErrSessionBusy) {
			t.Fatalf("child: %v", err)
		}
		return
	}
	s := Store{Root: t.TempDir(), PiDir: t.TempDir(), Enabled: true}
	a := s.New("first", "model")
	if err := s.State(&a); err != nil {
		t.Fatal(err)
	}
	if err := a.Pi.SaveEmpty(); err != nil {
		t.Fatal(err)
	}
	release, err := s.TrySessionTurn(a)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	other, err := s.TrySessionTurn(s.New("second", "model"))
	if err != nil {
		t.Fatal(err)
	}
	defer other()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSessionTurnLock$")
	cmd.Env = append(os.Environ(), "HOSHI_TEST_BUSY_PI_PATH="+a.Pi.Path())
	cmd.Stderr, cmd.Stdout = os.Stderr, os.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	t.Logf("turn lock helper pid=%d", cmd.Process.Pid)
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	release()
	retry, err := s.TrySessionTurn(a)
	if err != nil {
		t.Fatal(err)
	}
	retry()
}
