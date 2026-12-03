// Command hashpw prints a password hash for ADMIN_PASSWORD_HASH.
//
//	go run ./cmd/hashpw
//
// It reads the password from standard input so it never lands in your shell history.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
)

func main() {
	fmt.Fprint(os.Stderr, "Studio password (min 12 characters): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "no password read")
		os.Exit(1)
	}
	h, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(h)
}
