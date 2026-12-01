package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	notifykit "github.com/simtabi/go-notifykit/src"
	"github.com/spf13/cobra"

	"github.com/simtabi/browser-foreman/src/internal/config"
	"github.com/simtabi/browser-foreman/src/internal/notify"
)

func launchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "launch",
		Short: "Open the page, first starting the server in the background when it is not running (what the Mac app runs)",
		Long: "Opens the page in the default browser, signed in, as `open` does. When no server answers, it first starts\n" +
			"`browser-foreman serve --no-open` in the background, with its output in app.log in the state folder, and waits\n" +
			"for it. Browser Foreman.app runs this; a failure shows as a desktop notification, since the app has no window.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, out := cmd.Context(), cmd.OutOrStdout()
			_, c, err := load()
			if err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			logPath := filepath.Join(c.Storage.Path, "app.log")
			l := launcher{
				Running: func(ctx context.Context) (string, bool) {
					addr := serverAddr(ctx, c)
					return addr, answers(ctx, addr)
				},
				Start: func() error {
					if err := os.MkdirAll(c.Storage.Path, 0o700); err != nil {
						return err
					}
					return startDetached(exe, []string{"serve", "--no-open"}, logPath)
				},
				Open: func(ctx context.Context, addr string) error {
					link, err := pageLink(ctx, c, addr)
					if err != nil {
						return err
					}
					showPage(ctx, out, link, true)
					return nil
				},
				Wait:  time.Minute,
				Every: 250 * time.Millisecond,
				Log:   logPath,
			}
			err = l.run(ctx)
			if err != nil {
				tellDesktop(ctx, c, err)
			}
			return err
		},
	}
}

// launcher opens the page, starting the server first when none answers. Each step is a field, so a test can stand
// in for the server and the browser.
type launcher struct {
	Running func(ctx context.Context) (addr string, ok bool) // where the server is, and whether it answers there
	Start   func() error                                     // start a server in the background
	Open    func(ctx context.Context, addr string) error     // open the page of the server at addr
	Wait    time.Duration                                    // how long a started server has to answer
	Every   time.Duration                                    // how often to ask meanwhile
	Log     string                                           // where the started server writes, named in errors
}

func (l launcher) run(ctx context.Context) error {
	if addr, ok := l.Running(ctx); ok {
		return l.Open(ctx, addr)
	}
	if err := l.Start(); err != nil {
		return fmt.Errorf("could not start Browser Foreman: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, l.Wait)
	defer cancel()
	for {
		if addr, ok := l.Running(ctx); ok {
			return l.Open(ctx, addr)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Browser Foreman started but did not answer within %s: see %s", l.Wait, l.Log)
		case <-time.After(l.Every):
		}
	}
}

// tellDesktop shows a launch failure as a notification: the app that ran launch has no terminal to print it in.
func tellDesktop(ctx context.Context, c config.Config, err error) {
	n, nerr := notify.New(c, io.Discard)
	if nerr != nil {
		return
	}
	_, _ = n.Send(ctx, notifykit.Notification{Title: "Browser Foreman could not open", Body: err.Error(), Group: "launch"})
}
