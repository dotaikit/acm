package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: releasearchive SOURCE DESTINATION COMMIT_TIMESTAMP")
		os.Exit(2)
	}
	seconds, err := strconv.ParseInt(os.Args[3], 10, 64)
	if err == nil {
		err = archive(os.Args[1], os.Args[2], time.Unix(seconds, 0).UTC())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func archive(dir, destination string, stamp time.Time) (err error) {
	output, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, output.Close()) }()
	if strings.HasSuffix(destination, ".zip") {
		writer := zip.NewWriter(output)
		defer func() { err = errors.Join(err, writer.Close()) }()
		return writeMembers(dir, "acm.exe", func(name string, _ int64, mode os.FileMode) (io.Writer, error) {
			header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp}
			header.SetMode(mode)
			return writer.CreateHeader(header)
		})
	}
	gzipWriter := gzip.NewWriter(output)
	defer func() { err = errors.Join(err, gzipWriter.Close()) }()
	writer := tar.NewWriter(gzipWriter)
	defer func() { err = errors.Join(err, writer.Close()) }()
	return writeMembers(dir, "acm", func(name string, size int64, mode os.FileMode) (io.Writer, error) {
		return writer, writer.WriteHeader(&tar.Header{
			Name: name, Size: size, Mode: int64(mode), ModTime: stamp, Format: tar.FormatUSTAR,
		})
	})
}

func writeMembers(dir, executable string, open func(string, int64, os.FileMode) (io.Writer, error)) error {
	for _, member := range []struct {
		name string
		mode os.FileMode
	}{{"README.md", 0o644}, {executable, 0o755}} {
		file, err := os.Open(filepath.Join(dir, member.name))
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err == nil {
			var destination io.Writer
			destination, err = open(filepath.Base(dir)+"/"+member.name, info.Size(), member.mode)
			if err == nil {
				_, err = io.Copy(destination, file)
			}
		}
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	return nil
}
