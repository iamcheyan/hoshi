//go:build !unix

package tabs

import "os/exec"

type tabProcess struct{}

func configureTabProcess(_ *exec.Cmd) *tabProcess { return &tabProcess{} }
func (*tabProcess) start()                        {}
func (*tabProcess) finish()                       {}
