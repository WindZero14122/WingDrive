package main

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

var (
	buildVersion, updateKey, updateURL string
	errManifest                        = errors.New("invalid signed release")
	errPackage                         = errors.New("invalid update package")
	versionPattern                     = regexp.MustCompile(`^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\+(0|[1-9][0-9]{0,4})$`)
)

type updateFile struct {
	Name, SHA256 string
	Size         int64
}
type updatePlan struct {
	Product, Version string
	Files            []updateFile
	Newer            bool `json:"-"`
	local, feed      string
	transport        http.RoundTripper
}

// Use the same four 16-bit components as the Windows installer.
func versionNumber(s string) (uint64, bool) {
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	var n uint64
	for _, p := range m[1:] {
		v, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return 0, false
		}
		n = n<<16 | v
	}
	return n, true
}

func updateDirectory(dir string) bool {
	if !filepath.IsAbs(dir) || (runtime.GOOS == "windows" && len(filepath.VolumeName(dir)) != 2) {
		return false
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		info, err := os.Lstat(d)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if filepath.Dir(d) == d {
			return true
		}
	}
}

func (p *updatePlan) open(ctx context.Context, name string) (io.ReadCloser, error) {
	if p.local != "" {
		if !updateDirectory(p.local) {
			return nil, os.ErrInvalid
		}
		root, err := os.OpenRoot(p.local)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return nil, os.ErrInvalid
		}
		return root.Open(name)
	}
	u, err := url.Parse(p.feed)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") {
		return nil, errManifest
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.JoinPath(name).String(), nil)
	if err != nil {
		return nil, err
	}
	client := http.Client{Transport: p.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, os.ErrNotExist
	}
	return res.Body, nil
}

func checkUpdate(ctx context.Context, local, feed, key, current string, transport http.RoundTripper) (*updatePlan, error) {
	der, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return nil, errManifest
	}
	public, err := x509.ParsePKIXPublicKey(der)
	pub, ok := public.(*rsa.PublicKey)
	if err != nil || !ok || pub.N.BitLen() < 3072 {
		return nil, errManifest
	}
	p := &updatePlan{local: local, feed: feed, transport: transport}
	f, err := p.open(ctx, "wingdrive-update.json")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(data) > 16384 {
		return nil, errManifest
	}
	var envelope struct{ Payload, Signature []byte }
	if json.Unmarshal(data, &envelope) != nil {
		return nil, errManifest
	}
	hash := sha256.Sum256(envelope.Payload)
	if rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], envelope.Signature) != nil || json.Unmarshal(envelope.Payload, p) != nil || p.Product != "WingDrive-windows-x64" || len(p.Files) != 2 {
		return nil, errManifest
	}
	old, ok := versionNumber(current)
	next, valid := versionNumber(p.Version)
	if !ok || !valid {
		return nil, errManifest
	}
	expected := []string{"WingDrive-" + strings.Split(p.Version, "+")[0] + "-windows-x64-setup.exe", "WingDrive-windows-x64.zip"}
	for i, file := range p.Files {
		digest, err := hex.DecodeString(file.SHA256)
		if file.Name != expected[i] || file.Size < 1 || file.Size > 256<<20 || err != nil || len(digest) != 32 {
			return nil, errManifest
		}
	}
	p.Newer = next > old
	if !p.Newer {
		p.Files = nil
	}
	return p, nil
}

func (p *updatePlan) save(ctx context.Context, name, dir string) (string, error) {
	if !p.Newer || !updateDirectory(dir) {
		return "", errManifest
	}
	for _, file := range p.Files {
		if file.Name != name {
			continue
		}
		dest := filepath.Join(dir, name)
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			return "", os.ErrExist
		}
		src, err := p.open(ctx, name)
		if err != nil {
			return "", err
		}
		defer src.Close()
		tmp, err := os.CreateTemp(dir, ".wing-update-*.part")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(src, file.Size+1))
		closeErr := tmp.Close()
		if err != nil || closeErr != nil || n != file.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), file.SHA256) {
			return "", errPackage
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err = publish(tmp.Name(), dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	return "", errManifest
}
