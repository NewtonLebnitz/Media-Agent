package caption

func Frames(ms, fps int) int {
	if ms <= 0 || fps <= 0 {
		return 0
	}
	return ms * fps / 1000
}
