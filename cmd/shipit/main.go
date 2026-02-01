package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

func verifyGitHubSignature(secret []byte, body []byte, sigHeader string) bool {
	if len(secret) == 0 || sigHeader == "" {
		return true
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(sigHeader))
}

func webhookHandler(secret []byte, workdir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "failed to read body", http.StatusBadRequest)
			return
		}
		sig := r.Header.Get("X-Hub-Signature-256")
		if !verifyGitHubSignature(secret, body, sig) {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		// Minimal parsing of repository info is left to deploy script; for now, trigger deploy worker
		go func() {
			log.Println("Received webhook, running deploy worker")
			if err := runDeploy(workdir); err != nil {
				log.Println("deploy failed:", err)
			} else {
				log.Println("deploy finished")
			}
		}()
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte("deploy started"))
	}
}

func runDeploy(workdir string) error {
	// Example safe workflow:
	// - If `shipit/repo` exists, pull; otherwise clone a placeholder repo configured by operator
	target := filepath.Join(workdir, "app")
	if _, err := os.Stat(target); os.IsNotExist(err) {
		// clone placeholder repo if SHIPIT_REPO env set
		repo := os.Getenv("SHIPIT_REPO")
		if repo == "" {
			log.Println("SHIPIT_REPO not set; skipping clone")
			return nil
		}
		cmd := exec.Command("git", "clone", "--depth", "1", repo, target)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("git clone failed: %w", err)
		}
	} else {
		// pull
		cmd := exec.Command("git", "-C", target, "pull")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("git pull failed: %w", err)
		}
	}
	// If deploy script exists, run it
	deployScript := filepath.Join(target, "shipit", "deploy.sh")
	if _, err := os.Stat(deployScript); err == nil {
		cmd := exec.Command("/bin/bash", deployScript)
		cmd.Dir = target
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("deploy script failed: %w", err)
		}
	} else {
		log.Println("no deploy script found; deploy is a no-op")
	}
	// After deploy, attempt to start supervised process if present
	go func() {
		if err := superviseApp(target); err != nil {
			log.Println("superviseApp error:", err)
		}
	}()
	return nil
}

func superviseApp(appDir string) error {
	// Look for common run scripts or binaries
	candidates := []string{
		filepath.Join(appDir, "shipit", "run.sh"),
		filepath.Join(appDir, "run.sh"),
	}
	var runPath string
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			runPath = c
			break
		}
	}
	if runPath == "" {
		// try to find an executable in appDir
		files, _ := os.ReadDir(appDir)
		for _, f := range files {
			if f.Type().IsRegular() {
				p := filepath.Join(appDir, f.Name())
				info, _ := os.Stat(p)
				if info.Mode()&0111 != 0 {
					runPath = p
					break
				}
			}
		}
	}
	if runPath == "" {
		return fmt.Errorf("no runnable artifact found in %s", appDir)
	}

	logs := filepath.Join(appDir, "shipit-logs")
	os.MkdirAll(logs, 0755)

	for {
		cmd := exec.Command("/bin/bash", "-c", runPath)
		stdout, _ := os.Create(filepath.Join(logs, fmt.Sprintf("out-%d.log", time.Now().Unix())))
		stderr, _ := os.Create(filepath.Join(logs, fmt.Sprintf("err-%d.log", time.Now().Unix())))
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		cmd.Dir = appDir
		log.Printf("starting supervised process: %s", runPath)
		if err := cmd.Start(); err != nil {
			log.Printf("failed to start process: %v", err)
			return err
		}
		// wait for process to exit
		err := cmd.Wait()
		stdout.Close()
		stderr.Close()
		if err != nil {
			log.Printf("process exited with error: %v; restarting in 3s", err)
		} else {
			log.Printf("process exited normally; restarting in 3s")
		}
		time.Sleep(3 * time.Second)
	}
}

func main() {
	var port int
	var workdir string
	var secret string
	var autocertDomain string
	var autocertCache string
	flag.IntVar(&port, "port", 8080, "port to listen on")
	flag.StringVar(&workdir, "workdir", "/tmp/shipit", "working directory for clones")
	flag.StringVar(&secret, "secret", "", "webhook secret")
	flag.StringVar(&autocertDomain, "autocert-domain", "", "domain to enable autocert TLS for (enable when provided)")
	flag.StringVar(&autocertCache, "autocert-cache", "/tmp/shipit-autocert", "directory to cache ACME certs")
	flag.Parse()

	if err := os.MkdirAll(workdir, 0755); err != nil {
		log.Fatalf("failed to create workdir: %v", err)
	}

	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	http.HandleFunc("/webhook", webhookHandler([]byte(secret), workdir))
	http.HandleFunc("/proxy", proxyHandler())

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", port),
		ReadHeaderTimeout: 5 * time.Second,
	}

	if autocertDomain != "" {
		m := &autocert.Manager{
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(autocertDomain),
			Cache:      autocert.DirCache(autocertCache),
		}
		srv.TLSConfig = m.TLSConfig()
		log.Printf("shipit listening with autocert on %s (workdir=%s)", srv.Addr, workdir)
		if err := srv.ListenAndServeTLS("", ""); err != nil {
			log.Fatalf("server failed: %v", err)
		}
		return
	}

	log.Printf("shipit listening on %s (workdir=%s)", srv.Addr, workdir)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

func proxyHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("target")
		if target == "" {
			http.Error(w, "missing target", http.StatusBadRequest)
			return
		}
		u, err := url.Parse(target)
		if err != nil {
			http.Error(w, "invalid target", http.StatusBadRequest)
			return
		}
		rp := httputil.NewSingleHostReverseProxy(u)
		rp.ServeHTTP(w, r)
	}
}
