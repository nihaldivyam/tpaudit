// Command tpaudit searches the Teleport audit log from the command line and
// prints matching events as newline-delimited JSON.
//
// Teleport's own CLIs cannot do this: `tsh recordings ls` and `tctl recordings
// ls` return only session recordings the caller participated in, and tctl has
// no general audit-event search. This talks to the same SearchEvents RPC the
// web UI's Audit Log page uses, reusing the certificates `tsh login` already
// wrote to ~/.tsh.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gravitational/teleport/api/client"
	"github.com/gravitational/teleport/api/types"
)

// maxPageSize is the largest limit the auth server accepts on a single
// GetEvents call. Larger values are rejected outright rather than clamped, so
// we page at this size and stop once -limit events have been emitted.
const maxPageSize = 1000

// version is overridden at build time:
//
//	go build -ldflags "-X main.version=$(git describe --tags)"
var version = "dev"

func main() {
	log := func(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

	from := flag.String("from", "", "start of time range, RFC3339 UTC (required), e.g. 2026-08-13T00:00:00Z")
	to := flag.String("to", "", "end of time range, RFC3339 UTC (required)")
	kinds := flag.String("kinds", "", "comma-separated event types to return; empty means all (e.g. exec,kube.request)")
	limit := flag.Int("limit", 1000, "maximum number of events to emit in total")
	search := flag.String("search", "", "server-side free-text filter; matches events containing ANY of the words, so prefer filtering the JSON locally")
	proxy := flag.String("proxy", os.Getenv("TELEPORT_PROXY"), "Teleport proxy address, e.g. teleport.example.com:443 (defaults to $TELEPORT_PROXY, then the active tsh profile)")
	order := flag.String("order", "asc", "sort by event time: asc or desc")
	showVersion := flag.Bool("version", false, "print version and exit")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "tpaudit %s - search the Teleport audit log\n\nUsage:\n  tpaudit -from <RFC3339> -to <RFC3339> [flags]\n\nFlags:\n", buildVersion())
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nRequires a current login (`tsh login --proxy=...`).\nEvents are written to stdout as newline-delimited JSON; the summary goes to stderr.\n")
	}
	flag.Parse()

	if *showVersion {
		fmt.Printf("tpaudit %s\n", buildVersion())
		return
	}

	if *from == "" || *to == "" {
		flag.Usage()
		os.Exit(2)
	}

	fromT, err := time.Parse(time.RFC3339, *from)
	if err != nil {
		log("invalid -from: %v", err)
		os.Exit(2)
	}
	toT, err := time.Parse(time.RFC3339, *to)
	if err != nil {
		log("invalid -to: %v", err)
		os.Exit(2)
	}
	if !toT.After(fromT) {
		log("invalid range: -to must be after -from")
		os.Exit(2)
	}

	var eventOrder types.EventOrder = types.EventOrderAscending
	switch strings.ToLower(*order) {
	case "asc":
	case "desc":
		eventOrder = types.EventOrderDescending
	default:
		log("invalid -order %q: want asc or desc", *order)
		os.Exit(2)
	}

	var eventTypes []string
	if *kinds != "" {
		for _, k := range strings.Split(*kinds, ",") {
			if k = strings.TrimSpace(k); k != "" {
				eventTypes = append(eventTypes, k)
			}
		}
	}

	ctx := context.Background()

	// With no explicit proxy the profile written by `tsh login` supplies the
	// address, so the tool carries no site-specific configuration.
	cfg := client.Config{Credentials: []client.Credentials{client.LoadProfile("", "")}}
	if *proxy != "" {
		cfg.Addrs = []string{*proxy}
	}

	clt, err := client.New(ctx, cfg)
	if err != nil {
		log("connect: %v", err)
		log("hint: run `tsh login --proxy=<host>:443`, or pass -proxy")
		os.Exit(1)
	}
	defer clt.Close()

	enc := json.NewEncoder(os.Stdout)
	var (
		startKey string
		total    int
	)
	for total < *limit {
		pageSize := min(*limit-total, maxPageSize)

		evts, next, err := clt.SearchEvents(ctx, fromT, toT, "default", eventTypes, pageSize, eventOrder, startKey, *search)
		if err != nil {
			log("search: %v", err)
			os.Exit(1)
		}
		for _, e := range evts {
			if err := enc.Encode(e); err != nil {
				log("encode: %v", err)
				os.Exit(1)
			}
			total++
		}
		if next == "" || len(evts) == 0 {
			break
		}
		startKey = next
	}
	log("total events: %d", total)
}

// buildVersion reports the ldflags-injected version, falling back to the
// module version recorded by `go install`.
func buildVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
