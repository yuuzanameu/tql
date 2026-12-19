package sshtunnel

import (
	"io"
	"net"
	"os"
	"strings"
	"time"
)

// The Windows OpenSSH agent listens on a named pipe, which opens like a file.
const agentPipe = `\\.\pipe\openssh-ssh-agent`

// dialAgent reaches the running ssh-agent: the pipe or socket SSH_AUTH_SOCK names,
// else the Windows agent's pipe.
func dialAgent() (io.ReadWriter, error) {
	sock := os.Getenv("SSH_AUTH_SOCK")
	switch {
	case sock == "":
		sock = agentPipe
	case !strings.HasPrefix(sock, `\\.\pipe\`):
		return net.DialTimeout("unix", sock, 2*time.Second)
	}
	return os.OpenFile(sock, os.O_RDWR, 0)
}
