// nomi-daemon runs Nomi Core headlessly on Linux servers without Wails/GTK/X11.
// Supports static links (nomi-link://v1), SSH stdin bootstrap pairing, and local
// 0600 daemonctl management. See docs/design/remote-desktop-relay.md §5.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/bootstrap"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/daemonctl"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell/headlessshell"
)

func main() {
	// Capture and scrub NOMI_LINK* immediately so child processes never inherit root keys.
	bootLink, err := captureBootstrapLink()
	if err != nil {
		log.Fatalf("[nomi-daemon] %v", err)
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout, bootLink); err != nil {
		fmt.Fprintf(os.Stderr, "nomi-daemon: %v\n", err)
		os.Exit(1)
	}
}

func captureBootstrapLink() (string, error) {
	link := strings.TrimSpace(os.Getenv("NOMI_LINK"))
	_ = os.Unsetenv("NOMI_LINK")
	linkFile := strings.TrimSpace(os.Getenv("NOMI_LINK_FILE"))
	_ = os.Unsetenv("NOMI_LINK_FILE")
	if link != "" {
		return link, nil
	}
	if linkFile == "" {
		return "", nil
	}
	raw, err := security.ReadPrivateFile(linkFile)
	if err != nil {
		return "", fmt.Errorf("read NOMI_LINK_FILE: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

func resolveUserData() string {
	return hostports.DefaultPaths().UserData()
}

func run(args []string, stdin io.Reader, stdout io.Writer, bootLink string) error {
	userData := resolveUserData()
	if err := security.InstallHeadlessKeyring(filepath.Join(userData, security.HeadlessKeyringDirName)); err != nil {
		return fmt.Errorf("init headless keyring: %w", err)
	}
	if len(args) == 0 || args[0] == "serve" {
		return runServe(userData, bootLink)
	}
	switch args[0] {
	case "link":
		return runLink(userData, args[1:], stdin, stdout)
	case "pair":
		return runPair(userData, args[1:], stdin, stdout)
	case "devices":
		return runDevices(userData, args[1:], stdout)
	case "relay":
		return runRelay(userData, args[1:], stdin, stdout)
	case "status":
		return runStatus(userData, stdout)
	default:
		return fmt.Errorf("unknown subcommand %q (expected: serve | link | pair | devices | relay | status)", args[0])
	}
}

func runServe(userData, bootLink string) error {
	var ctlSrv *daemonctl.Server
	defer func() {
		if ctlSrv != nil {
			ctlSrv.Close()
		}
	}()
	emptyDist := fstest.MapFS{
		"frontend/dist/index.html": &fstest.MapFile{Data: []byte("<!doctype html>")},
	}
	return bootstrap.Run(bootstrap.Options{
		Dist:          emptyDist,
		NewShell:      func(cfg shell.Config) shell.Shell { return headlessshell.New(cfg) },
		BootstrapLink: bootLink,
		OnPhoneCtlReady: func(svc *mobilecp.Service) {
			srv, err := daemonctl.Start(userData, svc)
			if err != nil {
				log.Printf("[nomi-daemon] daemonctl start failed: %v", err)
				return
			}
			ctlSrv = srv
			log.Printf("[nomi-daemon] headless control server ready (userData=%s)", userData)
		},
	})
}

func runLink(userData string, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: nomi-daemon link <create|import|revoke>")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("link create", flag.ContinueOnError)
		name := fs.String("name", "", "display name for the connecting desktop")
		relay := fs.String("relay", "", "wss:// relay base URL (optional if already configured)")
		scopes := fs.String("scopes", "control", "comma-separated scopes")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		req := daemonctl.Request{
			Op:       "link.create",
			Name:     *name,
			RelayURL: *relay,
			Scopes:   splitCSV(*scopes),
		}
		raw, err := callOrOffline(userData, req, func(svc *mobilecp.Service) (any, error) {
			return svc.CreateStaticLink(req.Name, req.Scopes, req.RelayURL, "")
		})
		if err != nil {
			return err
		}
		var info mobilecp.StaticLinkInfo
		if err := json.Unmarshal(raw, &info); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, info.Link)
		return err
	case "import":
		for _, a := range args[1:] {
			if a == "--link" || a == "-link" || strings.HasPrefix(a, "--link=") || strings.HasPrefix(a, "-link=") {
				return errors.New("refusing plaintext --link argument (use --stdin or --link-file to avoid exposing keys in process listings)")
			}
		}
		fs := flag.NewFlagSet("link import", flag.ContinueOnError)
		useStdin := fs.Bool("stdin", false, "read nomi-link://v1#... from stdin")
		linkFile := fs.String("link-file", "", "read nomi-link://v1#... from a 0600 file")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var uri string
		switch {
		case *useStdin:
			line, err := readTrimmed(stdin)
			if err != nil {
				return err
			}
			uri = line
		case *linkFile != "":
			raw, err := security.ReadPrivateFile(*linkFile)
			if err != nil {
				return err
			}
			uri = strings.TrimSpace(string(raw))
		default:
			return errors.New("specify --stdin or --link-file")
		}
		req := daemonctl.Request{Op: "link.import", Link: uri}
		raw, err := callOrOffline(userData, req, func(svc *mobilecp.Service) (any, error) {
			return svc.ImportStaticLink(req.Link)
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s\n", raw)
		return err
	case "revoke":
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			return errors.New("usage: nomi-daemon link revoke <deviceId>")
		}
		req := daemonctl.Request{Op: "link.revoke", DeviceID: strings.TrimSpace(args[1])}
		raw, err := callOrOffline(userData, req, func(svc *mobilecp.Service) (any, error) {
			err := svc.RevokeDevice(req.DeviceID)
			return map[string]any{"revoked": err == nil}, err
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s\n", raw)
		return err
	default:
		return fmt.Errorf("unknown link subcommand %q", args[0])
	}
}

func runPair(userData string, args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	useStdin := fs.Bool("stdin", false, "SSH bootstrap mode: read JSON request on stdin and write JSON response to stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*useStdin {
		return errors.New("interactive terminal pairing requires a running daemon; use `nomi-daemon link create --name <label>` or `nomi-daemon pair --stdin`")
	}
	rawIn, err := readTrimmed(stdin)
	if err != nil {
		return err
	}
	var pairReq mobilecp.SSHPairRequest
	if err := json.Unmarshal([]byte(rawIn), &pairReq); err != nil {
		return fmt.Errorf("invalid pair stdin json: %w", err)
	}
	req := daemonctl.Request{Op: "pair.bootstrap", Pair: &pairReq}
	raw, err := callOrOffline(userData, req, func(svc *mobilecp.Service) (any, error) {
		return svc.IssueSSHBootstrapPair(pairReq)
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", raw)
	return err
}

func runDevices(userData string, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "list" {
		raw, err := callOrOffline(userData, daemonctl.Request{Op: "devices.list"}, func(svc *mobilecp.Service) (any, error) {
			return svc.State().Devices, nil
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s\n", raw)
		return err
	}
	if args[0] == "revoke" && len(args) >= 2 {
		id := strings.TrimSpace(args[1])
		raw, err := callOrOffline(userData, daemonctl.Request{Op: "devices.revoke", DeviceID: id}, func(svc *mobilecp.Service) (any, error) {
			err := svc.RevokeDevice(id)
			return map[string]any{"revoked": err == nil}, err
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s\n", raw)
		return err
	}
	return errors.New("usage: nomi-daemon devices <list|revoke <id>>")
}

func runRelay(userData string, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "set" {
		return errors.New("usage: nomi-daemon relay set --stdin")
	}
	fs := flag.NewFlagSet("relay set", flag.ContinueOnError)
	useStdin := fs.Bool("stdin", false, "read JSON {enabled,url,accessSecret?} from stdin")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if !*useStdin {
		return errors.New("relay set requires --stdin to avoid leaking access secrets in argv")
	}
	rawIn, err := readTrimmed(stdin)
	if err != nil {
		return err
	}
	var p struct {
		Enabled      bool    `json:"enabled"`
		URL          string  `json:"url"`
		AccessSecret *string `json:"accessSecret"`
	}
	if err := json.Unmarshal([]byte(rawIn), &p); err != nil {
		return err
	}
	req := daemonctl.Request{Op: "relay.set", RelayOn: &p.Enabled, RelayURL: p.URL, RelayAccess: p.AccessSecret}
	raw, err := callOrOffline(userData, req, func(svc *mobilecp.Service) (any, error) {
		if err := svc.SetRelay(p.Enabled, p.URL, p.AccessSecret); err != nil {
			return nil, err
		}
		return svc.State(), nil
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", raw)
	return err
}

func runStatus(userData string, stdout io.Writer) error {
	raw, err := callOrOffline(userData, daemonctl.Request{Op: "status"}, func(svc *mobilecp.Service) (any, error) {
		return svc.State(), nil
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s\n", raw)
	return err
}

func callOrOffline(userData string, req daemonctl.Request, offlineFn func(*mobilecp.Service) (any, error)) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw, err := daemonctl.Call(ctx, userData, req)
	if err == nil {
		return raw, nil
	}
	if !errors.Is(err, daemonctl.ErrOffline) {
		return nil, err
	}
	svc := mobilecp.New(mobilecp.Options{
		UserData:     userData,
		SettingsFile: filepath.Join(userData, "settings.json"),
	})
	out, err := offlineFn(svc)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

func readTrimmed(r io.Reader) (string, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 1<<20)
	var b strings.Builder
	for sc.Scan() {
		b.WriteString(sc.Text())
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}
