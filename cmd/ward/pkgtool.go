package main

import (
	"archive/zip"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"flag"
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

func runPkgCLI(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "ward pkg: expected subcommand (terminal-lib, channel-meta, next-alpha, release-manifest)")
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "terminal-lib":
		return runPkgTerminalLib(rest)
	case "channel-meta":
		return runPkgChannelMeta(rest)
	case "next-alpha":
		return runPkgNextAlpha(rest)
	case "release-manifest":
		return runPkgReleaseManifest(rest)
	default:
		fmt.Fprintf(os.Stderr, "ward pkg: unknown subcommand %q\n", sub)
		return 2
	}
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

func runPkgTerminalLib(args []string) int {
	fs := flag.NewFlagSet("ward pkg terminal-lib", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", "path to mygo-plugin.json")
	target := fs.String("target", "", "target platform key (e.g. darwin-arm64)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	name, sha, dlURL, err := resolveTerminalLib(*manifestPath, *target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg terminal-lib: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", name, sha, dlURL)
	return 0
}

func resolveTerminalLib(manifestPath, target string) (name, sha256Hex, dlURL string, err error) {
	if strings.TrimSpace(manifestPath) == "" || strings.TrimSpace(target) == "" {
		return "", "", "", fmt.Errorf("-manifest and -target are required")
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

func runPkgChannelMeta(args []string) int {
	fs := flag.NewFlagSet("ward pkg channel-meta", flag.ContinueOnError)
	mygoJSONPath := fs.String("mygo-json", "mygo.json", "path to mygo.json")
	channel := fs.String("channel", "release", "release channel (release|beta|alpha|dev)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	meta, err := resolveChannelMeta(*mygoJSONPath, *channel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg channel-meta: %v\n", err)
		return 1
	}
	fmt.Printf("%s %s %s\n", meta.BundleName, meta.BundleID, meta.DefaultVersion)
	return 0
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

func runPkgNextAlpha(args []string) int {
	fs := flag.NewFlagSet("ward pkg next-alpha", flag.ContinueOnError)
	feedPath := fs.String("feed", "", "path to existing release.json")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fmt.Println(computeNextAlphaVersion(*feedPath))
	return 0
}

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

func runPkgReleaseManifest(args []string) int {
	fs := flag.NewFlagSet("ward pkg release-manifest", flag.ContinueOnError)
	outDir := fs.String("out", "", "output directory containing the zip and destination release.json")
	version := fs.String("version", "", "release version")
	arch := fs.String("arch", "", "target architecture (e.g. arm64)")
	zipName := fs.String("zip", "", "zip file basename inside -out")
	page := fs.String("page", "", "optional release page URL")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := writeReleaseManifest(*outDir, *version, *arch, *zipName, *page); err != nil {
		fmt.Fprintf(os.Stderr, "ward pkg release-manifest: %v\n", err)
		return 1
	}
	return 0
}

func validateReleaseZip(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open release zip: %w", err)
	}
	defer r.Close()

	var rootApp string
	for _, f := range r.File {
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
			continue
		}
		if !strings.HasSuffix(top, ".app") {
			return fmt.Errorf("release archive contains path %q outside its .app bundle", name)
		}
		if rootApp == "" {
			rootApp = top
		} else if rootApp != top {
			return fmt.Errorf("release archive contains multiple top-level bundles (%q, %q)", rootApp, top)
		}
	}
	if rootApp == "" {
		return fmt.Errorf("release archive contains no .app bundle")
	}
	return nil
}

func writeReleaseManifest(outDir, version, arch, zipName, page string) error {
	if strings.TrimSpace(outDir) == "" || strings.TrimSpace(version) == "" || strings.TrimSpace(arch) == "" || strings.TrimSpace(zipName) == "" {
		return fmt.Errorf("-out, -version, -arch, and -zip are required")
	}
	zipPath := filepath.Join(outDir, zipName)
	if err := validateReleaseZip(zipPath); err != nil {
		return err
	}
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha512.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	shaHex := hex.EncodeToString(h.Sum(nil))

	notes := []string{}
	if out, err := exec.Command("git", "log", "-20", "--format=%s").Output(); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				notes = append(notes, trimmed)
			}
		}
	}

	manifest := pkgReleaseManifest{
		Version: version,
		Notes:   notes,
		Page:    page,
		Builds: []pkgReleaseBuild{
			{
				Arch:   arch,
				File:   zipName,
				Size:   size,
				SHA512: shaHex,
			},
		},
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
