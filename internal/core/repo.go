package core

import "strings"

// GitHubRepository parses a GitHub repository home URL as (name, cloneURL, true).
// Only `https://github.com/<owner>/<name>` is accepted: never credentials, other git
// transports, or command-line options.
func GitHubRepository(input string) (name, cloneURL string, ok bool) {
	rest, hasPrefix := strings.CutPrefix(strings.TrimSpace(input), "https://github.com/")
	if !hasPrefix {
		return "", "", false
	}
	rest = strings.TrimSuffix(rest, "/")
	owner, rawName, hasSlash := strings.Cut(rest, "/")
	if !hasSlash || owner == "" || rawName == "" {
		return "", "", false
	}
	for i := 0; i < len(owner); i++ {
		b := owner[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-') {
			return "", "", false
		}
	}
	for i := 0; i < len(rawName); i++ {
		b := rawName[i]
		if !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '.' || b == '-') {
			return "", "", false
		}
	}
	cleanName := strings.TrimSuffix(rawName, ".git")
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		return "", "", false
	}
	return cleanName, "https://github.com/" + owner + "/" + cleanName + ".git", true
}
