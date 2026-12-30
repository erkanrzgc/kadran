package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// sudo ortamı temizleyebilir. Bağlantı bilgisini komut satırına koymadan aktar.
const remotePorts = `set -euo pipefail
p=/usr/local/lib/kadran/ports
[[ -x $p ]] || { echo "ports: Upgrade the server first" >&2; exit 1; }
IFS= read -r SSH_CONNECTION
export SSH_CONNECTION
exec "$p" "$@"`

var holdID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func securityPorts(ctx context.Context, opts KeyOptions, verb, value string, stdout io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	run := func(out io.Writer, args ...string) error {
		var stderr bytes.Buffer
		o := opts.options()
		o.Stderr = &stderr
		o.freshConnection = args[0] == "keep"
		cmd := `printf '%s\n' "${SSH_CONNECTION-}" | ` + privileged(o, remotePorts, args...)
		code, err := sshRun(ctx, o, cmd, nil, out)
		if err != nil {
			return err
		}
		if code == 0 {
			return nil
		}
		if code != sshTransportFailure {
			for _, line := range strings.Split(stderr.String(), "\n") {
				if msg, ok := strings.CutPrefix(line, "ports: "); ok {
					return errors.New(msg)
				}
			}
		}
		return errors.New("check the admin SSH connection, passwordless sudo and port status")
	}
	if verb == "ports" {
		if value != "" {
			return errors.New("give only the admin target")
		}
		return run(stdout, "list")
	}
	port, proto, _ := strings.Cut(value, "/")
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port || (proto != "tcp" && proto != "udp") {
		return errors.New("enter a port from 1 to 65535 followed by /tcp or /udp")
	}
	if verb == "open" {
		return run(stdout, "open", proto, port)
	}
	var reply bytes.Buffer
	if err := run(&reply, "hold", proto, port); err != nil {
		return err
	}
	id := strings.TrimSuffix(reply.String(), "\n")
	if !holdID.MatchString(id) {
		return errors.New("invalid port confirmation from the server")
	}
	return run(stdout, "keep", id)
}
