package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/simtabi/browser-foreman/src/internal/macapp"
	"github.com/simtabi/browser-foreman/src/internal/notify"
	"github.com/simtabi/browser-foreman/src/internal/version"
)

func appCmd() *cobra.Command {
	c := &cobra.Command{Use: "app", Short: "Make Browser Foreman.app, which opens the page from Finder or the Dock (macOS)"}
	var binary, out, ver string
	bundle := &cobra.Command{
		Use:   "bundle",
		Short: "Write Browser Foreman.app around a browser-foreman binary (`make app` runs it)",
		Long: "Writes an app bundle holding the binary, a launcher that runs `browser-foreman launch`, and the logo as its\n" +
			"icon. Opening the app starts the server in the background when it is not running, then opens the page in the\n" +
			"default browser. The app has no window or Dock icon of its own. Sign it before opening it on Apple silicon:\n" +
			"`make app` does (an ad-hoc signature, for this Mac).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			bin, err := os.ReadFile(binary)
			if err != nil {
				return err
			}
			if ver == "" {
				ver = version.Version
			}
			b := macapp.Bundle{Binary: bin, Version: ver, Icon: notify.IconPNG}
			if err := b.Write(out); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s (%s)\n", out, ver)
			return nil
		},
	}
	bundle.Flags().StringVar(&binary, "binary", "", "the browser-foreman binary to put in the app (required)")
	bundle.Flags().StringVar(&out, "out", "", "the app to write, a path ending in .app (required)")
	bundle.Flags().StringVar(&ver, "version", "", "the binary's version (default: this program's)")
	_ = bundle.MarkFlagRequired("binary")
	_ = bundle.MarkFlagRequired("out")
	c.AddCommand(bundle)
	return c
}
