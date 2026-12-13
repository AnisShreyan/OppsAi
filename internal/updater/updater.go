package updater

import (
	"errors"
	"os"
	"syscall"
)

const installer = "/usr/local/lib/oppsai/current/install.sh"

func RunInstalled(args ...string) error {
	if os.Getuid() != 0 || os.Geteuid() != 0 {
		return errors.New("installer operation requires root")
	}
	environment := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	return syscall.Exec(installer, append([]string{installer}, args...), environment)
}
