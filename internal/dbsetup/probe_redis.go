package dbsetup

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
)

// probeRedis, parolasız PING yollar. Oturum açmaz; sağlıklı yanıt parolanın
// istenmesidir. Sunucu parolayı, verisini yüklerken de soruyor (ölçüldü): yükleyen
// bir Redis de burada Accepting görünür.
func probeRedis(ctx context.Context, addr string) (State, string) {
	return exchange(ctx, addr, []byte("PING\r\n"), func(r io.Reader) (State, string) {
		line, err := bufio.NewReader(io.LimitReader(r, probeMaxBody)).ReadString('\n')
		if err != nil {
			return Silent, fmt.Sprintf("no answer: %v", err)
		}
		return classifyRedis(strings.TrimRight(line, "\r\n"))
	})
}

func classifyRedis(line string) (State, string) {
	kind, _, _ := strings.Cut(line, " ")
	switch {
	case kind == "-NOAUTH", line == "-ERR max number of clients reached":
		return Accepting, ""
	case kind == "-LOADING":
		return Starting, "the server is loading its data"
	case line == "+PONG":
		return Silent, "the server did not ask for a password"
	case strings.HasPrefix(kind, "-"):
		return Silent, fmt.Sprintf("the server answered with error %q", kind[1:])
	default:
		return Silent, "the answer is not from Redis"
	}
}
