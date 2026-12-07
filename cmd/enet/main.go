// Command enet uses ENet Tools' core without its window: it lists the nodes
// in a link, file or subscription, and opens one as a local port.
//
//	enet parse [file | subscription URL]          (stdin without one)
//	enet run [flags] <share link | file | subscription URL>
//
// Flags of run:
//
//	-node N     which node, counting from 1 (default 1)
//	-port N     the local port (default: the first free from 20000)
//	-type T     mixed, socks5 or http (default mixed)
//	-listen IP  127.0.0.1, or 0.0.0.0 with -user and -pass
//	-user, -pass
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"enet-tools/internal/engine"
	"enet-tools/internal/importer"
	"enet-tools/internal/model"
	"enet-tools/internal/ports"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "parse":
		err = parse(os.Args[2:])
	case "run":
		err = run(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "enet:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "用法：enet parse [文件|订阅地址]\n      enet run [-node N] [-port N] [-type mixed|socks5|http] [-listen IP] [-user U -pass P] <分享链接|文件|订阅地址>")
	os.Exit(2)
}

func parse(args []string) error {
	src := "-"
	if len(args) > 0 {
		src = args[0]
	}
	nodes, err := load(src)
	if err != nil {
		return err
	}
	for i, n := range nodes {
		fmt.Printf("%3d  %-9s  %-40s  %s:%d\n", i+1, n.Proto, n.Name, n.Server, n.Port)
	}
	return nil
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	index := fs.Int("node", 1, "which node, counting from 1")
	port := fs.Int("port", 0, "local port (default: the first free from 20000)")
	typ := fs.String("type", string(model.Mixed), "mixed, socks5 or http")
	listen := fs.String("listen", "127.0.0.1", "address to listen on")
	user := fs.String("user", "", "user name")
	pass := fs.String("pass", "", "password")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("要给一个分享链接、文件或订阅地址")
	}
	nodes, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	n, err := pick(nodes, *index)
	if err != nil {
		return err
	}
	m := model.Mapping{Port: *port, Type: model.ProxyType(*typ), NodeID: n.ID, Listen: *listen, Enabled: true}
	if *user != "" || *pass != "" {
		m.Auth = &model.Auth{User: *user, Pass: *pass}
	}
	checker := ports.New(20000, 29999)
	if m.Port == 0 {
		if m.Port, err = checker.Next(20000, nil); err != nil {
			return err
		}
	} else if err := checker.Check(m.Port, nil, 0); err != nil {
		return fmt.Errorf("端口 %d：%w", m.Port, err)
	}
	r, err := engine.NewMihomo().Start(m, n)
	if err != nil {
		return err
	}
	defer r.Stop()
	fmt.Printf("%s  →  %s（%s %s:%d）\n按 Ctrl+C 停止\n", proxyURL(m, r.Addr()), n.Name, n.Proto, n.Server, n.Port)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	return nil
}

// load reads nodes from a share link, a file, a subscription URL, or "-"
// for stdin.
func load(src string) ([]model.Node, error) {
	var text []byte
	var err error
	switch {
	case src == "-":
		text, err = io.ReadAll(os.Stdin)
	case strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://"):
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		text, err = importer.Fetch(ctx, http.DefaultClient, src)
	case strings.Contains(src, "://"):
		text = []byte(src)
	default:
		text, err = os.ReadFile(src)
	}
	if err != nil {
		return nil, err
	}
	nodes, errs := importer.Parse(text, model.SourceManual)
	for _, e := range errs {
		if len(nodes) > 0 {
			fmt.Fprintln(os.Stderr, "跳过：", e)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.Join(errs...)
	}
	for i := range nodes {
		nodes[i].ID = importer.NewID()
	}
	return nodes, nil
}

// pick is the index-th node, counting from 1.
func pick(nodes []model.Node, index int) (model.Node, error) {
	if index < 1 || index > len(nodes) {
		return model.Node{}, fmt.Errorf("没有第 %d 个节点（共 %d 个）", index, len(nodes))
	}
	return nodes[index-1], nil
}

// proxyURL is what to give a fingerprint browser for m listening at addr.
func proxyURL(m model.Mapping, addr string) string {
	scheme := "socks5"
	if m.Type == model.HTTP {
		scheme = "http"
	}
	cred := ""
	if m.Auth != nil {
		cred = m.Auth.User + ":" + m.Auth.Pass + "@"
	}
	return scheme + "://" + cred + addr
}
