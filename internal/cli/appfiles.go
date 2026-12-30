package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	appFilesUsage = "usage: kadran app files [-part service] <app> [/folder] [target], or " +
		"kadran app files -get /path/to/file [-o file] <app> [target]"
	// maxDownload, sunucunun gönderdiği en büyük dosya (apprun.MaxFileBytes).
	maxDownload = 5 << 20
	// İlk çağrı iş imajını hazırlıyor.
	appFilesTimeout = 5 * time.Minute
)

type appFilesOpts struct{ get, out, part *string }

func (c *cli) appFilesFlags() (*flag.FlagSet, *appFilesOpts) {
	fs := c.newFlagSet("app files")
	return fs, &appFilesOpts{
		get:  fs.String("get", "", "download this file instead of listing a folder (at most 5 MB)"),
		out:  fs.String("o", "", "with -get: where to save it; an existing file is never replaced"),
		part: fs.String("part", "", "look inside a side service of the app instead, e.g. mysql"),
	}
}

// runAppFiles, `app files`: klasör listeler ya da tek dosya indirir (K-203).
func (c *cli) runAppFiles(ctx context.Context, args []string) int {
	fs, o := c.appFilesFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return c.argCountError(appFilesUsage)
	}
	app, rest := rest[0], rest[1:]
	folder := "/"
	if *o.get == "" && len(rest) > 0 && strings.HasPrefix(rest[0], "/") {
		folder, rest = rest[0], rest[1:]
	}
	if len(rest) > 1 {
		return c.argCountError(appFilesUsage)
	}
	target := ""
	if len(rest) == 1 {
		target = rest[0]
	}
	local := ""
	switch {
	case *o.get != "":
		var err error
		if local, err = localName(*o.get, *o.out); err != nil {
			return c.fail(err)
		}
	case *o.out != "":
		return c.usageError("-o goes with -get")
	}

	ctx, cancel := context.WithTimeout(ctx, appFilesTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, target)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	if *o.get != "" {
		err = c.downloadAppFile(ctx, conn.RPC(), &kadranv1.ReadAppFileRequest{AppId: app, Path: *o.get, Part: *o.part}, local)
	} else {
		err = c.listAppFiles(ctx, conn.RPC(), &kadranv1.ListAppFilesRequest{AppId: app, Path: folder, Part: *o.part})
	}
	if status.Code(err) == codes.Unimplemented {
		err = fmt.Errorf("the server cannot show app files — upgrade it: %w", err)
	}
	if err != nil {
		return c.fail(err)
	}
	return ExitOK
}

func (c *cli) listAppFiles(ctx context.Context, rpc kadranv1.KadranServiceClient, req *kadranv1.ListAppFilesRequest) error {
	resp, err := rpc.ListAppFiles(ctx, req)
	if err != nil {
		return err
	}
	if len(resp.GetFiles()) == 0 {
		fmt.Fprintf(c.stdout, "%s is empty.\n", shownName(req.GetPath()))
		return nil
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 4, 2, ' ', 0)
	for _, f := range resp.GetFiles() {
		size, name := "-", shownName(f.GetName())
		switch f.GetKind() {
		case "file":
			size = strconv.FormatUint(f.GetSizeBytes(), 10)
		case "dir":
			name += "/"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", f.GetKind(), size,
			time.Unix(f.GetModifiedUnix(), 0).Format("2006-01-02 15:04"), name)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if n := resp.GetHidden(); n > 0 {
		fmt.Fprintf(c.stderr, "%d more are not shown — name a folder inside this one.\n", n)
	}
	return nil
}

func (c *cli) downloadAppFile(ctx context.Context, rpc kadranv1.KadranServiceClient, req *kadranv1.ReadAppFileRequest, local string) error {
	stream, err := rpc.ReadAppFile(ctx, req)
	if err != nil {
		return err
	}
	data, err := receiveAppFile(stream)
	if err != nil {
		return err
	}
	if err := writeNew(local, data); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "Saved %s (%d bytes)\n", shownName(local), len(data))
	return nil
}

// receiveAppFile, dosyayı toplar ve özetini DOĞRULAR; doğrulanmayan içerik
// diske hiç yazılmaz.
func receiveAppFile(stream grpc.ServerStreamingClient[kadranv1.ReadAppFileResponse]) ([]byte, error) {
	var data []byte
	want := ""
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(data)+len(msg.GetData()) > maxDownload {
			return nil, errors.New("the server sent more than 5 MB")
		}
		data = append(data, msg.GetData()...)
		want = msg.GetSha256()
	}
	if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
		return nil, errors.New("the file did not arrive whole and was NOT saved — try again")
	}
	return data, nil
}

// localName, indirilen dosyanın yazılacağı yolu seçer. -o verilmediyse uzaktaki
// ad bu klasöre yazılabilecek düz bir ad olmalı (Windows'ta "a\b" ya da "a:b"
// başka yere yazardı).
func localName(remote, out string) (string, error) {
	name := out
	if name == "" {
		name = path.Base(remote)
		if name == "/" || strings.ContainsAny(name, `\:`) || strings.ContainsFunc(name, unicode.IsControl) || !filepath.IsLocal(name) {
			return "", errors.New("choose where to save the file with -o")
		}
	}
	if _, err := os.Lstat(name); err == nil {
		return "", fmt.Errorf("%s already exists — choose another name with -o", shownName(name))
	}
	return name, nil
}

// writeNew, var olan dosyanın üstüne yazmaz. İçerik parola taşıyabilir: 0600.
func writeNew(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("could not save the file: %w", err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(fmt.Errorf("could not save the file: %w", err), os.Remove(name))
	}
	return nil
}

// shownName, görünmeyen karakter taşıyan adı kaçırarak gösterir: dosya adını
// uygulama seçer ve terminal kaçış dizisi taşıyabilir.
func shownName(name string) string {
	if strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) || r == unicode.ReplacementChar }) {
		return strconv.QuoteToGraphic(name)
	}
	return name
}
