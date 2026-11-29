package skills

import "golang.org/x/sys/unix"

func exchangeClaudeSettings(from, to string) error {
	return unix.RenameatxNp(unix.AT_FDCWD, from, unix.AT_FDCWD, to, uint32(unix.RENAME_SWAP))
}
