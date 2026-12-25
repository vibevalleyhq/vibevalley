package main

import (
	"archive/zip"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type csePkgCmd struct {
	TerminalLib     pkgTerminalLibCmd     `cmd:"" name:"terminal-lib" help:"Resolve terminal native library metadata from mygo-plugin.json."`
	ChannelMeta     pkgChannelMetaCmd     `cmd:"" name:"channel-meta" help:"Resolve bundle name, bundle ID, and default version for a release channel."`
	NextAlpha       pkgNextAlphaCmd       `cmd:"" name:"next-alpha" help:"Compute the next alpha version from an existing release.json feed."`
	ReleaseManifest pkgReleaseManifestCmd `cmd:"" name:"release-manifest" help:"Validate a release zip and write release.json."`
}

type pkgTerminalLibCmd struct {
	Manifest string `name:"manifest" help:"Path to mygo-plugin.json."`
	Target   string `name:"target" help:"Target platform key (e.g. darwin-arm64)."`
}

func (c *pkgTerminalLibCmd) run() int {
	name, sha, dlURL, err := resolveTerminalLib(c.Manifest, c.Target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse pkg terminal-lib: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", name, sha, dlURL)
	return 0
}

type pkgChannelMetaCmd struct {
	MygoJSON string `name:"mygo-json" default:"mygo.json" help:"Path to mygo.json."`
	Channel  string `name:"channel" default:"release" help:"Release channel (release|beta|alpha|dev)."`
}

func (c *pkgChannelMetaCmd) run() int {
	meta, err := resolveChannelMeta(c.MygoJSON, c.Channel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cse pkg channel-meta: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", meta.BundleName, meta.BundleID, meta.DefaultVersion)
	return 0
}

type pkgNextAlphaCmd struct {
	Feed string `name:"feed" help:"Path to existing release.json."`
}

func (c *pkgNextAlphaCmd) run() int {
	fmt.Println(computeNextAlphaVersion(c.Feed))
	return 0
}

type pkgReleaseManifestCmd struct {
	Out     string `name:"out" help:"Output directory containing the zip and destination release.json."`
	Version string `name:"version" help:"Release version."`
	Arch    string `name:"arch" help:"Target architecture (e.g. arm64)."`
	Zip     string `name:"zip" help:"Zip file basename inside --out."`
	Page    string `name:"page" help:"Optional release page URL."`
}

func (c *pkgReleaseManifestCmd) run() int {
	if err := writeReleaseManifest(c.Out, c.Version, c.Arch, c.Zip, c.Page); err != nil {
		fmt.Fprintf(os.Stderr, "cse pkg release-manifest: %v\n", err)
		return 1
	}
	return 0
}

type mygoPluginManifest struct {
	Libraries []struct {
		Files map[string]struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
			URL    string `json:"url"`
		} `json:"files"`
	} `json:"libraries"`
}

func resolveTerminalLib(manifestPath, target string) (name, sha256Hex, dlURL string, err error) {
	if strings.TrimSpace(manifestPath) == "" || strings.TrimSpace(target) == "" {
		return "", "", "", fmt.Errorf("--manifest and --target are required")
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", "", "", err
	}
	var m mygoPluginManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", "", err
	}
	if len(m.Libraries) == 0 {
		return "", "", "", fmt.Errorf("no libraries in %s", manifestPath)
	}
	entry, ok := m.Libraries[0].Files[target]
	if !ok || entry.Name == "" || entry.SHA256 == "" || entry.URL == "" {
		return "", "", "", fmt.Errorf("target %q not found in %s", target, manifestPath)
	}
	return entry.Name, entry.SHA256, entry.URL, nil
}

type pkgChannelMeta struct {
	BundleName     string
	BundleID       string
	DefaultVersion string
}

func resolveChannelMeta(mygoJSONPath, channel string) (pkgChannelMeta, error) {
	base := "0.9.0"
	if raw, err := os.ReadFile(mygoJSONPath); err == nil {
		var cfg struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.Version) != "" {
			base = strings.TrimSpace(cfg.Version)
		}
	}
	switch channel {
	case "release":
		return pkgChannelMeta{BundleName: "VibeValley", BundleID: "dev.vibevalley.app", DefaultVersion: base}, nil
	case "beta":
		return pkgChannelMeta{BundleName: "VibeValley-Beta", BundleID: "dev.vibevalley.app.beta", DefaultVersion: base + "-beta.1"}, nil
	case "alpha":
		return pkgChannelMeta{BundleName: "VibeValley-Alpha", BundleID: "dev.vibevalley.app.alpha", DefaultVersion: "0.0.1-alpha.1"}, nil
	case "dev":
		return pkgChannelMeta{BundleName: "VibeValley-Dev", BundleID: "dev.vibevalley.app.dev", DefaultVersion: "0.0.0"}, nil
	default:
		return pkgChannelMeta{}, fmt.Errorf("unsupported channel %q (expected release, beta, alpha, or dev)", channel)
	}
}

var alphaVersionRe = regexp.MustCompile(`^(.+-alpha\.)(\d+)$`)

func computeNextAlphaVersion(feedPath string) string {
	const defaultAlpha = "0.0.1-alpha.1"
	if strings.TrimSpace(feedPath) == "" {
		return defaultAlpha
	}
	raw, err := os.ReadFile(feedPath)
	if err != nil {
		return defaultAlpha
	}
	var doc struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return defaultAlpha
	}
	m := alphaVersionRe.FindStringSubmatch(strings.TrimSpace(doc.Version))
	if len(m) != 3 {
		return defaultAlpha
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return defaultAlpha
	}
	return fmt.Sprintf("%s%d", m[1], n+1)
}

type pkgReleaseBuild struct {
	Arch   string `json:"arch"`
	File   string `json:"file"`
	Size   int64  `json:"size"`
	SHA512 string `json:"sha512"`
}

type pkgReleaseManifest struct {
	Version string            `json:"version"`
	Notes   []string          `json:"notes"`
	Page    string            `json:"page"`
	Builds  []pkgReleaseBuild `json:"builds"`
}

func validateReleaseZip(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open release zip: %w", err)
	}
	defer r.Close()

	var rootApp string
	for _, f := range r.File {
		if err := validateZipEntry(f, &rootApp); err != nil {
			return err
		}
	}
	if rootApp == "" {
		return fmt.Errorf("release archive contains no .app bundle")
	}
	return nil
}

func validateZipEntry(f *zip.File, rootApp *string) error {
	if f.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("release archive contains symbolic link %q (rejected by self-updater)", f.Name)
	}
	name := f.Name
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "\x00") {
		return fmt.Errorf("release archive contains unsafe path %q", name)
	}
	parts := strings.Split(name, "/")
	if slices.Contains(parts, "..") {
		return fmt.Errorf("release archive contains path traversal %q", name)
	}
	top := parts[0]
	if top == "__MACOSX" {
		return nil
	}
	if !strings.HasSuffix(top, ".app") {
		return fmt.Errorf("release archive contains path %q outside its .app bundle", name)
	}
	if *rootApp == "" {
		*rootApp = top
		return nil
	}
	if *rootApp != top {
		return fmt.Errorf("release archive contains multiple top-level bundles (%q, %q)", *rootApp, top)
	}
	return nil
}

func writeReleaseManifest(outDir, version, arch, zipName, page string) error {
	if strings.TrimSpace(outDir) == "" || strings.TrimSpace(version) == "" || strings.TrimSpace(arch) == "" || strings.TrimSpace(zipName) == "" {
		return fmt.Errorf("--out, --version, --arch, and --zip are required")
	}
	zipPath := filepath.Join(outDir, zipName)
	if err := validateReleaseZip(zipPath); err != nil {
		return err
	}
	size, shaHex, err := hashFileSHA512(zipPath)
	if err != nil {
		return err
	}
	manifest := pkgReleaseManifest{
		Version: version,
		Notes:   recentGitCommitNotes(),
		Page:    page,
		Builds: []pkgReleaseBuild{{
			Arch:   arch,
			File:   zipName,
			Size:   size,
			SHA512: shaHex,
		}},
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	tmpPath := filepath.Join(outDir, "release.json.tmp")
	finalPath := filepath.Join(outDir, "release.json")
	if err := os.WriteFile(tmpPath, encoded, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, finalPath)
}

func hashFileSHA512(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha512.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

func recentGitCommitNotes() []string {
	notes := []string{}
	out, err := exec.Command("git", "log", "-20", "--format=%s").Output()
	if err != nil {
		return notes
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			notes = append(notes, trimmed)
		}
	}
	return notes
}
