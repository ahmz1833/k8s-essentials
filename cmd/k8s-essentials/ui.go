package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os/exec"
	"runtime"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/ahmz1833/k8s-essentials/internal/deploy"
	"github.com/ahmz1833/k8s-essentials/internal/run"
	"github.com/ahmz1833/k8s-essentials/internal/server"
	"github.com/ahmz1833/k8s-essentials/web"
)

func uiCommand(place *place) *cobra.Command {
	var port uint16
	var noBrowser bool
	command := &cobra.Command{
		Use:   "ui",
		Short: "Manage your clusters in the browser",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if err := place.checkFolder(); err != nil {
				return err
			}
			pages, err := web.Files()
			if err != nil {
				return err
			}
			if _, err := fs.Stat(pages, "index.html"); err != nil {
				return errors.New("this build has no UI; run make build")
			}
			var config net.ListenConfig
			listener, err := config.Listen(command.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
			if err != nil {
				return err
			}
			ui := &server.Server{
				Root:     place.root,
				Clusters: place.clusters,
				Pages:    pages,
				Runner:   run.Shell{Out: io.Discard},
				Deployer: func(name string, out io.Writer) (deploy.Deployer, error) { return place.deployer(name, out, false) },
			}
			return ui.Run(command.Context(), listener, func(url string) {
				fmt.Fprintf(command.OutOrStdout(), "Open %s\nAnyone with this link can use your cluster credentials. Press Ctrl+C to stop.\n", url)
				if !noBrowser {
					openBrowser(command, url)
				}
			})
		},
	}
	command.Flags().Uint16Var(&port, "port", 0, "port to listen on (default any free one)")
	command.Flags().BoolVar(&noBrowser, "no-browser", false, "only print the link")
	return command
}

// openBrowser is a convenience: the link is printed as well, so failing is fine.
func openBrowser(command *cobra.Command, url string) {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	_ = exec.CommandContext(command.Context(), opener, url).Start() //nolint:gosec // The link is our own.
}
