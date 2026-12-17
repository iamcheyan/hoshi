package tabs

import (
	"os"

	"github.com/muesli/cancelreader"
)

type terminalInput struct {
	data []byte
	err  error
}

func readTerminalInput(in *os.File) (<-chan terminalInput, func(), error) {
	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return nil, nil, err
	}
	input := make(chan terminalInput, 8)
	done := make(chan struct{})
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			buf := make([]byte, 4096)
			n, err := reader.Read(buf)
			select {
			case input <- terminalInput{buf[:n], err}:
			case <-done:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return input, func() {
		close(done)
		if reader.Cancel() {
			<-readDone
		}
		_ = reader.Close()
	}, nil
}
