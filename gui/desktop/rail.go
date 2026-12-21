package desktop

func (s *Shell) railVisible(it NavItem) bool {
	if it.Group == "debug" {
		return s.DebugEnabled
	}
	return true
}
