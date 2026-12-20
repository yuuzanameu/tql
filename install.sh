#!/bin/sh
# Installs the latest tql on Linux or macOS, into ~/.local/bin, without sudo:
#
#   curl -fsSL https://raw.githubusercontent.com/yuuzanameu/tql/main/install.sh | sh
#
# TQL_INSTALL_DIR chooses another folder and TQL_VERSION (v0.1.1) another release.
# Running it again updates.
set -eu

fail() {
	echo "tql install: $*" >&2
	exit 1
}

# Everything is in a function called on the last line, so that a download cut off
# half way runs nothing.
main() {
	repo=https://github.com/yuuzanameu/tql
	dir=${TQL_INSTALL_DIR:-$HOME/.local/bin}

	case $(uname -s) in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "there is no release for $(uname -s); see $repo#install" ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "there is no release for $(uname -m); build from source: $repo#build-from-source" ;;
	esac
	# A shell running under Rosetta says x86_64 on an Apple silicon Mac.
	if [ $os = darwin ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ]; then
		arch=arm64
	fi

	tag=${TQL_VERSION:-}
	if [ -z "$tag" ]; then
		# The "latest" page redirects to the release's own, which ends in its tag.
		latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest") ||
			fail "cannot reach GitHub"
		tag=${latest##*/}
	fi
	file=tql_${tag#v}_${os}_$arch.tar.gz

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	echo "downloading tql $tag for $os/$arch"
	curl -fsSL -o "$tmp/$file" "$repo/releases/download/$tag/$file" || fail "cannot download $file"
	curl -fsSL -o "$tmp/checksums.txt" "$repo/releases/download/$tag/checksums.txt" ||
		fail "cannot download checksums.txt"

	if command -v sha256sum >/dev/null 2>&1; then
		got=$(sha256sum "$tmp/$file")
	else
		got=$(shasum -a 256 "$tmp/$file")
	fi
	want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
	[ -n "$want" ] && [ "${got%% *}" = "$want" ] || fail "the download does not match its checksum"

	tar -xzf "$tmp/$file" -C "$tmp" tql
	mkdir -p "$dir"
	# Replaced by renaming, which works while the old one is running.
	cp "$tmp/tql" "$dir/.tql.new"
	chmod 755 "$dir/.tql.new"
	mv "$dir/.tql.new" "$dir/tql"
	echo "installed $("$dir/tql" -version) in $dir"

	case :$PATH: in
	*:"$dir":*) echo "run it with: tql" ;;
	*)
		case ${SHELL:-} in
		*/zsh) rc='~/.zshrc' ;;
		*/bash) if [ $os = darwin ]; then rc='~/.bash_profile'; else rc='~/.bashrc'; fi ;;
		*) rc='~/.profile' ;;
		esac
		echo
		echo "$dir is not on your PATH yet. To be able to type just \"tql\", run:"
		echo
		case ${SHELL:-} in
		*/fish) echo "  fish_add_path $dir" ;;
		*) echo "  echo 'export PATH=\"$dir:\$PATH\"' >> $rc && export PATH=\"$dir:\$PATH\"" ;;
		esac
		;;
	esac
}

main
