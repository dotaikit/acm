//go:build !unix

package core

import "os"

func StartClientNoticeRefresh(string, string) {}

func RefreshClientNotice(string, string) {}

func openNoticeFile(path string) *os.File {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	file, _ := os.Open(path)
	return file
}
