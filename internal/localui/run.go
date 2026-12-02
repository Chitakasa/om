package localui

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Exec is the real Runner: the child gets no terminal (so om asks nothing and prints no colour), its own session
// where the system has them (no controlling terminal, so nothing it starts can prompt in the one `om ui` runs in; and
// `om logs -f` and the engine command it starts end together), and is stopped when ctx ends.
func Exec(ctx context.Context, dir string, argv []string, stdin io.Reader, w io.Writer) int {
	if len(argv) == 0 {
		return 127
	}
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Dir = dir
	c.Env = append(os.Environ(), "NO_COLOR=1")
	c.Stdin = stdin
	c.Stdout, c.Stderr = w, w
	c.WaitDelay = 2 * time.Second
	ownGroup(c)
	err := c.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee) && ee.ExitCode() >= 0:
		return ee.ExitCode()
	case ctx.Err() != nil:
		return 130
	}
	return 127
}
