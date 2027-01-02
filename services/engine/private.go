package main

import (
	"net/http"
	"regexp"
	"strings"
)

var (
	// A Kubernetes Service name, alone or qualified as name.namespace[.svc[.cluster-domain]].
	privateHost = regexp.MustCompile(
		`(?i)^hasura-(auth|storage)-service(\.[a-z0-9-]+(\.svc(\.[a-z0-9-]+)*)?)?\.?(:[0-9]+)?$`,
	)
	mountedPath = regexp.MustCompile(`^/(auth|storage|graphql)(/|$)`)
)

// mountPrivateHost adds the same mount and marker as ingress. Change the request
// in place so net/http can remove multipart files through the request it created.
func mountPrivateHost(r *http.Request) {
	service := privateHost.FindStringSubmatch(r.Host)
	if service == nil {
		return
	}

	// A custom domain can look like either private name. A caller that only
	// forwards the marker, unlike ingress, hasn't added a mount.
	if isIngressRequest(r) && mountedPath.MatchString(r.URL.Path) {
		return
	}

	// Let ServeMux redirect unclean paths before adding the mount. It skips CONNECT.
	if r.Method != http.MethodConnect && r.URL.JoinPath().EscapedPath() != r.URL.EscapedPath() {
		return
	}

	mount := "/" + strings.ToLower(service[1])

	r.URL.Path = mount + r.URL.Path
	if r.URL.RawPath != "" {
		r.URL.RawPath = mount + r.URL.RawPath
	}

	// Gin repeats an absolute-form target in redirects, which would hide the mount
	// from publicSlashRedirects.
	r.URL.Scheme, r.URL.Host, r.URL.User = "", "", nil
	r.Header.Set(ingressHeader, "1")
}
