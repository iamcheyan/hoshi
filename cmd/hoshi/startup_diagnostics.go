package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/iamcheyan/hoshi/internal/startupdiag"
	"github.com/iamcheyan/hoshi/internal/store"
)

const startupLogRunEnv = "HOSHI_STARTUP_LOG_RUN"

func openStartupLog(role string, started time.Time) *startupdiag.Log {
	state, err := store.StateDirectory()
	if err != nil {
		return nil
	}
	base := filepath.Join(state, "diagnostics")
	if role == "frontend" {
		log, _ := startupdiag.New(base, role, started)
		return log
	}
	log, _ := startupdiag.Open(base, os.Getenv(startupLogRunEnv), role, started)
	return log
}

func finishStartupLog(log *startupdiag.Log, exitCode int, notify bool, stderr io.Writer) {
	log.Number("process.exit", "code", exitCode)
	complete := log.Close()
	if !notify {
		return
	}
	if log == nil {
		fmt.Fprintln(stderr, "Hoshi startup log unavailable: could not create a private log in the Hoshi state directory.")
		return
	}
	if !complete {
		fmt.Fprintln(stderr, "Hoshi startup log is incomplete: writing the log failed.")
	}
	fmt.Fprintf(stderr, "Hoshi startup logs: %q\n", log.Dir())
}
