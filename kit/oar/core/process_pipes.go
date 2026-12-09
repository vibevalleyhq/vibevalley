package core

import (
	"io"
	"os"
	"os/exec"
)

// openChildPipes opens stdin via StdinPipe and stdout/stderr via independent os.Pipe pairs so
// concurrent cmd.Wait() cannot close the read ends before reader goroutines finish draining them.
func openChildPipes(cmd *exec.Cmd) (stdin io.WriteCloser, stdoutR, stdoutW, stderrR, stderrW *os.File, err error) {
	stdin, err = cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	stdoutR, stdoutW, err = os.Pipe()
	if err != nil {
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	stderrR, stderrW, err = os.Pipe()
	if err != nil {
		_, _ = stdoutR.Close(), stdoutW.Close()
		return nil, nil, nil, nil, nil, IoError(err.Error())
	}
	cmd.Stdout, cmd.Stderr = stdoutW, stderrW
	return stdin, stdoutR, stdoutW, stderrR, stderrW, nil
}
