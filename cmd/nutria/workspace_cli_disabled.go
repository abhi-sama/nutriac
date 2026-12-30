//go:build !nutria_experimental_workspace || (!darwin && !linux)

package main

import "io"

const workspaceCLIAvailable = false
const workspaceHelpLine = ""

func runWorkspaceCLI(_ []string, _ io.Reader, _, _ io.Writer) int { return 2 }
