// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Command tlsfront stands in for nginx in the local end-to-end check of scripts/e2e: it
// terminates TLS for one server name and passes the WebSocket path on to a backend, the way
// deploy/nginx/site.conf does on a node. A handshake for any other name fails and any other
// path gets the connection closed, like the "return 444" of the nginx files.
//
// With an https backend it plays a CDN edge in front of a node: it opens its own TLS
// connection to the node, checked against the test CA.
//
// Each ClientHello is logged as a short digest of its versions, cipher suites, extensions and
// groups, so that a check can tell the TLS fingerprints of clients apart.
//
// It is a test tool, not part of a node.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
)

const shutdownTimeout = 5 * time.Second

type options struct {
	listen      string
	name        string
	certFile    string
	keyFile     string
	path        string
	backend     string
	backendName string
	backendCA   string
}

func main() {
	var opts options
	flag.StringVar(&opts.listen, "listen", "127.0.0.1:8443", "address to listen on")
	flag.StringVar(&opts.name, "name", "", "the only server name a client may ask for")
	flag.StringVar(&opts.certFile, "cert", "", "certificate chain for the server name")
	flag.StringVar(&opts.keyFile, "key", "", "private key of the certificate")
	flag.StringVar(&opts.path, "path", "", "WebSocket path, with the leading slash")
	flag.StringVar(&opts.backend, "backend", "", "http:// or https:// address the path is passed to")
	flag.StringVar(&opts.backendName, "backend-name", "", "server name for an https backend")
	flag.StringVar(&opts.backendCA, "backend-ca", "", "CA certificate that signed an https backend")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(opts, logger); err != nil {
		logger.Error("tlsfront stopped", "error", err)
		os.Exit(1)
	}
}

func run(opts options, logger *slog.Logger) error {
	if opts.name == "" || opts.certFile == "" || opts.keyFile == "" || opts.backend == "" ||
		!strings.HasPrefix(opts.path, "/") {
		return errors.New("-name, -cert, -key, -backend and -path (starting with /) are required")
	}

	certificate, err := tls.LoadX509KeyPair(opts.certFile, opts.keyFile)
	if err != nil {
		return fmt.Errorf("load certificate: %w", err)
	}
	proxy, err := newProxy(opts)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              opts.listen,
		Handler:           pathOnly(opts.path, proxy),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// nginx on a node offers h2 and http/1.1; a WebSocket client asks for http/1.1.
			NextProtos: []string{"h2", "http/1.1"},
			GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				logger.Info("client hello", "name", hello.ServerName, "digest", helloDigest(hello),
					"alpn", strings.Join(hello.SupportedProtos, ","))
				if hello.ServerName != opts.name {
					return nil, fmt.Errorf("unknown server name %q", hello.ServerName)
				}
				return &certificate, nil
			},
		},
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	failed := make(chan error, 1)
	go func() {
		logger.Info("tlsfront listening", "address", opts.listen, "name", opts.name, "backend", opts.backend)
		if err := server.ListenAndServeTLS("", ""); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// newProxy passes requests on to the backend and keeps the Host header of the client, as
// "proxy_set_header Host $host" does. httputil.ReverseProxy carries a WebSocket upgrade.
func newProxy(opts options) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(opts.backend)
	if err != nil {
		return nil, fmt.Errorf("backend: %w", err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if target.Scheme == "https" {
		roots, err := loadCA(opts.backendCA)
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = &tls.Config{ServerName: opts.backendName, RootCAs: roots, MinVersion: tls.VersionTLS12}
		// A WebSocket upgrade needs HTTP/1.1 to the backend.
		transport.ForceAttemptHTTP2 = false
	}

	return &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Host = request.In.Host
		},
		Transport: transport,
	}, nil
}

func loadCA(path string) (*x509.CertPool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("backend CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("backend CA %s: no certificate", path)
	}
	return roots, nil
}

// helloDigest identifies the shape of a ClientHello. It leaves out what browsers change on
// every connection: GREASE values and the order of extensions.
func helloDigest(hello *tls.ClientHelloInfo) string {
	extensions := withoutGrease(hello.Extensions)
	slices.Sort(extensions)
	curves := make([]uint16, len(hello.SupportedCurves))
	for i, curve := range hello.SupportedCurves {
		curves[i] = uint16(curve)
	}
	shape := fmt.Sprint(withoutGrease(hello.SupportedVersions), withoutGrease(hello.CipherSuites),
		extensions, withoutGrease(curves))
	sum := sha256.Sum256([]byte(shape))
	return fmt.Sprintf("%x", sum[:4])
}

// withoutGrease drops the reserved GREASE values of RFC 8701 (0x0a0a, 0x1a1a, ...).
func withoutGrease(values []uint16) []uint16 {
	return slices.DeleteFunc(slices.Clone(values), func(value uint16) bool {
		return value&0x0f0f == 0x0a0a && value>>8 == value&0xff
	})
}

// pathOnly serves the WebSocket path and drops the connection for anything else.
func pathOnly(path string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path || strings.HasPrefix(r.URL.Path, path+"/") {
			next.ServeHTTP(w, r)
			return
		}
		panic(http.ErrAbortHandler)
	})
}
