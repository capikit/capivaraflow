package container

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"capivaraflow/internal/oci"
)

// resolveUser turns an image's USER ("name", "uid", "name:group",
// "uid:gid") into numeric IDs using the image's /etc/passwd and /etc/group.
func resolveUser(lowers []string, spec string) (uid, gid int, err error) {
	name, group, hasGroup := strings.Cut(spec, ":")
	uid, gid = -1, -1
	if n, err := strconv.Atoi(name); err == nil {
		uid = n
	}
	for _, f := range readDB(lowers, "/etc/passwd") {
		if len(f) < 4 {
			continue
		}
		if f[0] == name || (uid >= 0 && f[2] == strconv.Itoa(uid)) {
			uid, _ = strconv.Atoi(f[2])
			gid, _ = strconv.Atoi(f[3])
			break
		}
	}
	if uid < 0 {
		return 0, 0, fmt.Errorf("user %q is not in the image's /etc/passwd", name)
	}
	if hasGroup {
		gid = -1
		if n, err := strconv.Atoi(group); err == nil {
			gid = n
		} else {
			for _, f := range readDB(lowers, "/etc/group") {
				if len(f) >= 3 && f[0] == group {
					gid, _ = strconv.Atoi(f[2])
					break
				}
			}
		}
		if gid < 0 {
			return 0, 0, fmt.Errorf("group %q is not in the image's /etc/group", group)
		}
	}
	if gid < 0 {
		gid = uid
	}
	return uid, gid, nil
}

// readDB reads a colon-separated file of the image (from its top-most
// layer that has it), without following links out of it.
func readDB(lowers []string, p string) [][]string {
	var f *os.File
	for _, root := range lowers {
		path, err := oci.SecureJoin(root, p)
		if err != nil {
			continue
		}
		if fi, err := os.Lstat(path); err == nil {
			if !fi.Mode().IsRegular() || oci.IsWhiteout(path, fi) {
				return nil // deleted (whiteout) or not a file
			}
			if f, err = os.Open(path); err != nil {
				return nil
			}
			break
		}
	}
	if f == nil {
		return nil
	}
	defer f.Close()
	var out [][]string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, strings.Split(line, ":"))
		}
	}
	return out
}
