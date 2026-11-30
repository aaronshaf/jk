package watch

// Key is a keyboard command in the watch UI.
type Key int

const (
	KeyQuit Key = iota + 1
	KeyRefresh
	KeyCopy
	KeyUp
	KeyDown
	KeyInterrupt
)

// ParseKeys turns raw terminal bytes into commands. Ctrl-C arrives as a byte
// because raw mode disables signal generation.
func ParseKeys(b []byte) []Key {
	var keys []Key
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case 'q', 'Q':
			keys = append(keys, KeyQuit)
		case 3:
			keys = append(keys, KeyInterrupt)
		case 'r', 'R':
			keys = append(keys, KeyRefresh)
		case 'c', 'C':
			keys = append(keys, KeyCopy)
		case 'k', 'K':
			keys = append(keys, KeyUp)
		case 'j', 'J':
			keys = append(keys, KeyDown)
		case 0x1b:
			if i+2 < len(b) && (b[i+1] == '[' || b[i+1] == 'O') {
				switch b[i+2] {
				case 'A':
					keys = append(keys, KeyUp)
				case 'B':
					keys = append(keys, KeyDown)
				}
				i += 2
			}
		}
	}
	return keys
}
