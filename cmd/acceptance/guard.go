package main

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// allowHostEnv names a throwaway rig (a lab VM, a scratch cluster) that may be driven by host, comma separated. It is never a live
// address: the run creates a channel, agents, a department and a work order, and on 2026-12-18 those showed up for real people.
const allowHostEnv = "HEARTH_ACCEPTANCE_ALLOW_HOST"

// checkTarget refuses any base that is not this machine (localhost or a loopback address, which is what CI's service container is) or a
// host the caller named in HEARTH_ACCEPTANCE_ALLOW_HOST for a scratch rig. It reads only the host, so a path or a port cannot sneak by.
func checkTarget(base, allow string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("acceptance: -base %q is not a URL with a host", base)
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	for _, a := range strings.Split(allow, ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" && a == host {
			return nil
		}
	}
	return fmt.Errorf("acceptance: refusing to run against %q. It writes test people, channels and departments, so it runs only against localhost or a scratch rig named in %s, never a live Hearth", host, allowHostEnv)
}

func refuseLiveTarget(base string) {
	if err := checkTarget(base, os.Getenv(allowHostEnv)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
