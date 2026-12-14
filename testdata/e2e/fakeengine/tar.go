package main

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// fakeTar is the helper container of `om backup` / `om restore` (`run --rm ... tar`): with FAKE_TAR it packs and unpacks
// the folders mounted into it, so a backup is a real tar file and a restore really puts the files back. A named volume
// is a folder under $FAKE_STATE/volumes.
func fakeTar(args []string) {
	vols := map[string]string{} // path inside the helper → folder on the machine
	for i, a := range args {
		if a == "-v" && i+1 < len(args) {
			if p := strings.SplitN(args[i+1], ":", 3); len(p) >= 2 {
				src := p[0]
				if !filepath.IsAbs(src) {
					src = filepath.Join(os.Getenv("FAKE_STATE"), "volumes", src)
					os.MkdirAll(src, 0o755)
				}
				vols[p[1]] = src
			}
		}
	}
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "tar -C /data -cf /out/"):
		file := args[len(args)-2]
		if i := strings.Index(file, "/out/"); i >= 0 {
			file = file[i+len("/out/"):]
		}
		packDir(vols["/data"], filepath.Join(vols["/out"], file))
	case strings.Contains(joined, "find . -type f -exec sha256sum"): // the check of a restore
		src := vols["/data"]
		filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(src, p)
			if b, err := os.ReadFile(p); err == nil {
				fmt.Printf("%x  ./%s\n", sha256.Sum256(b), rel)
			}
			return nil
		})
	case strings.Contains(joined, "tar -C /data -xpf"):
		file := args[len(args)-1]
		emptyDir(vols["/data"])
		unpackTar(filepath.Join(vols["/in"], file), vols["/data"])
	}
}

func packDir(src, out string) {
	f, err := os.Create(out)
	if err != nil {
		return
	}
	defer f.Close()
	tw := tar.NewWriter(f)
	defer tw.Close()
	filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		rel, e := filepath.Rel(src, p)
		if err != nil || e != nil || rel == "." {
			return nil
		}
		h, _ := tar.FileInfoHeader(info, "")
		h.Name = rel
		tw.WriteHeader(h)
		if info.Mode().IsRegular() {
			if in, err := os.Open(p); err == nil {
				io.Copy(tw, in)
				in.Close()
			}
		}
		return nil
	})
}

func emptyDir(dir string) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

func unpackTar(file, dst string) {
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err != nil {
			return
		}
		p := filepath.Join(dst, h.Name)
		if h.FileInfo().IsDir() {
			os.MkdirAll(p, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if out, err := os.Create(p); err == nil {
			io.Copy(out, tr)
			out.Close()
		}
	}
}

// longVolume turns "./data:/data[:ro]" or "name:/data" into the long form `compose config` prints.
func longVolume(s, first string) any {
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return s
	}
	v := map[string]any{"target": parts[1]}
	if strings.HasPrefix(parts[0], ".") || strings.HasPrefix(parts[0], "/") {
		src := parts[0]
		if !filepath.IsAbs(src) {
			src = filepath.Join(filepath.Dir(first), src)
		}
		v["type"], v["source"] = "bind", src
	} else {
		v["type"], v["source"] = "volume", parts[0]
	}
	if len(parts) > 2 && parts[2] == "ro" {
		v["read_only"] = true
	}
	return v
}
