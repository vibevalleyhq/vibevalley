package core

// OptString returns nil for empty strings and a pointer to s otherwise.
func OptString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// DerefString returns the string pointed to by p, or "" when p is nil.
func DerefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
