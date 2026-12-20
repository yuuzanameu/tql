#!/bin/sh
# Writes the licences of everything built into tql (the Go libraries it uses and
# Go itself) to THIRD_PARTY_LICENSES, which goes into each release archive: most
# of them require it. Fails if a library has no licence file.
set -eu
cd "$(dirname "$0")/.."

# The libraries differ a little between systems.
modules=$(for os in linux darwin windows; do
	CGO_ENABLED=0 GOOS=$os GOARCH=amd64 go list -deps -f \
		'{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/tql
done | sort -u)

# Go's own licence: in GOROOT, except where a Linux distribution moved it.
golicense="$(go env GOROOT)/LICENSE"
[ -f "$golicense" ] || golicense=/usr/share/licenses/go/LICENSE
[ -f "$golicense" ] || { echo "cannot find Go's licence" >&2; exit 1; }

{
	echo "tql includes the following software."
	printf '\n==== Go (standard library and runtime)\n\n'
	cat "$golicense"
	echo "$modules" | while IFS='|' read -r path version dir; do
		printf '\n==== %s %s\n' "$path" "$version"
		found=
		for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
			[ -f "$f" ] || continue
			echo
			cat "$f"
			found=1
		done
		[ -n "$found" ] || { echo "no licence file in $path" >&2; exit 1; }
	done
} >THIRD_PARTY_LICENSES
