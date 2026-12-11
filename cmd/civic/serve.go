package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/web"
)

func (a *app) serve(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", envOr("CIVIC_ADDR", "127.0.0.1:8080"), "address to listen on (use :8080 inside a container)")
	showPrivate := fs.Bool("show-private", false, "show private individuals' names in testimony (local admin use only)")
	readOnly := fs.Bool("read-only", envOr("CIVIC_READ_ONLY", "") == "1", "turn off controls that change data, such as starting crawls")
	allowHosts := fs.String("allow-host", envOr("CIVIC_ALLOW_HOSTS", ""), "comma-separated host names, besides localhost, allowed to use the controls")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: civic serve [--addr :8080] [--read-only] [--allow-host names] [--show-private]")
	}
	var policy privacy.Policy = privacy.Default{}
	if *showPrivate {
		policy = privacy.ShowAll{}
	}
	opts := web.Options{Policy: policy, Logger: a.log, Build: web.ReadBuildInfo(version), DataDir: a.dataDir, DBPath: a.dbPath}
	for _, h := range strings.Split(*allowHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			opts.AllowedHosts = append(opts.AllowedHosts, h)
		}
	}
	if !*readOnly {
		m, err := crawljob.New(a.ingest, a.store)
		if err != nil {
			return err
		}
		defer m.Close() // cancels a running crawl and records it as cancelled
		opts.Crawls = m
	}
	srv := &http.Server{
		Handler:           web.New(a.store, opts).Handler(),
		BaseContext:       func(net.Listener) context.Context { return ctx }, // ends live streams on Ctrl-C
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "civic UI on http://%s (Ctrl-C to stop)\n", displayAddr(ln.Addr()))
	if *showPrivate {
		fmt.Fprintln(a.out, "warning: --show-private is on; testimony names are not withheld")
	}
	if *readOnly {
		fmt.Fprintln(a.out, "read-only: crawl controls are off")
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// displayAddr turns a wildcard listen address into one a browser can open.
func displayAddr(a net.Addr) string {
	tcp, ok := a.(*net.TCPAddr)
	if !ok || !tcp.IP.IsUnspecified() {
		return a.String()
	}
	return fmt.Sprintf("localhost:%d", tcp.Port)
}
