package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mpKness/civic/internal/auth"
	"github.com/mpKness/civic/internal/crawljob"
	"github.com/mpKness/civic/internal/privacy"
	"github.com/mpKness/civic/internal/web"
)

func (a *app) serve(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", envOr("CIVIC_ADDR", "127.0.0.1:8080"), "address to listen on (use :8080 inside a container)")
	showPrivate := fs.Bool("show-private", false, "show private individuals' names in testimony to the signed-in admin")
	readOnly := fs.Bool("read-only", envOr("CIVIC_READ_ONLY", "") == "1", "turn off controls that change data, such as starting crawls")
	allowHosts := fs.String("allow-host", envOr("CIVIC_ALLOW_HOSTS", ""), "comma-separated host names, besides localhost, allowed to use the controls")
	clientIPHeader := fs.String("client-ip-header", envOr("CIVIC_CLIENT_IP_HEADER", ""), "header a proxy in front of civic sets to the client address, such as X-Forwarded-For (for sign-in limits)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: civic serve [--addr :8080] [--read-only] [--allow-host names] [--show-private] [--client-ip-header H]")
	}
	password, warning, err := adminPassword(os.Getenv("CIVIC_ADMIN_PASSWORD_HASH"), os.Getenv("CIVIC_ADMIN_PASSWORD"))
	if err != nil {
		return err
	}
	var policy privacy.Policy = privacy.Default{}
	if *showPrivate {
		policy = privacy.ShowAll{}
	}
	opts := web.Options{Policy: policy, Logger: a.log, Build: web.ReadBuildInfo(version), DataDir: a.dataDir, DBPath: a.dbPath,
		AdminPassword: password, ClientIPHeader: *clientIPHeader}
	for _, ad := range a.ingest.Registry.All() {
		opts.Sources = append(opts.Sources, web.Source{ID: ad.Info().ID, Name: ad.Info().Name})
	}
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
	if password == nil {
		fmt.Fprintln(a.out, "admin sign-in is off: set CIVIC_ADMIN_PASSWORD_HASH (see `civic hash-password`) to use crawls, review and status")
	}
	if warning != "" {
		fmt.Fprintln(a.out, "warning:", warning)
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

// adminPassword reads the admin password from the environment: a hash made
// by `civic hash-password` (preferred), or the password itself.
func adminPassword(hash, plain string) (*auth.Hash, string, error) {
	switch {
	case hash != "" && plain != "":
		return nil, "", errors.New("set CIVIC_ADMIN_PASSWORD_HASH or CIVIC_ADMIN_PASSWORD, not both")
	case hash != "":
		h, err := auth.ParseHash(hash)
		if err != nil {
			return nil, "", fmt.Errorf("CIVIC_ADMIN_PASSWORD_HASH: %w", err)
		}
		return h, "", nil
	case plain != "":
		h, err := auth.NewHash(plain)
		if err != nil {
			return nil, "", err
		}
		warning := "CIVIC_ADMIN_PASSWORD holds the password in plain text; for a server others can reach, use CIVIC_ADMIN_PASSWORD_HASH"
		if len([]rune(plain)) < auth.MinPasswordLength {
			warning = fmt.Sprintf("the admin password is shorter than %d characters", auth.MinPasswordLength)
		}
		return h, warning, nil
	}
	return nil, "", nil
}

// hashPassword reads a password from stdin and prints its hash.
func hashPassword(stdin io.Reader, stdout, stderr io.Writer) error {
	fmt.Fprintln(stderr, "Type the admin password and press Enter (it will show as you type; scripts/run-local.sh --set-password hides it):")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return errors.New("no password given on stdin")
	}
	h, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, h)
	return nil
}

// displayAddr turns a wildcard listen address into one a browser can open.
func displayAddr(a net.Addr) string {
	tcp, ok := a.(*net.TCPAddr)
	if !ok || !tcp.IP.IsUnspecified() {
		return a.String()
	}
	return fmt.Sprintf("localhost:%d", tcp.Port)
}
