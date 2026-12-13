//go:build !js && !wasip1

package nutria_test

import (
	nutria "github.com/nutria-lang/nutriac"
	"testing"
)

func TestEmbeddedHTTPSDeniesUnlistedHosts(t *testing.T) {
	const src = `pkg main
import net/http
fun Main() { http.TryGetJSON("https://sub.example.org/") }`
	checkError(t, nutria.RunOptions{Source: src}, "did not grant HTTPS access to sub.example.org")
	checkError(t, nutria.RunOptions{Source: src, HTTPSHosts: []string{"example.org"}}, "did not grant HTTPS access to sub.example.org")
	checkError(t, nutria.RunOptions{Source: src, HTTPSHosts: []string{"all"}}, "require exact hosts")
	checkError(t, nutria.RunOptions{Source: src, HTTPSHosts: []string{"*.example.org"}}, "invalid embedded HTTPS grants")
}
