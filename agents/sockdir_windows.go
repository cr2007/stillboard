package agents

// privateDir passes on Windows: the folder has no Unix owner and modes there.
func privateDir(string) error { return nil }
