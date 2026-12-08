#!/bin/sh
# Start a one-job GitHub Actions runner on this machine for the release hardware gate.
# Run it at the display, after you stop the live app. It takes one job with the label "display", then
# removes itself. Ctrl+C before a job also removes it. It needs gh with admin rights on the repo.
# Usage: scripts/hil-runner.sh
set -eu

repo=cr2007/stillboard
dir="${XDG_CACHE_HOME:-$HOME/.cache}/stillboard-hil-runner"
case $(uname -s)-$(uname -m) in
Linux-x86_64) os=linux-x64 ;;
Linux-aarch64) os=linux-arm64 ;;
*)
	echo "This script supports Linux x64 and arm64 only." >&2
	exit 1
	;;
esac

# The newest runner, checked against the hash in its release notes.
tag=$(gh release view --repo actions/runner --json tagName --jq .tagName)
ver=${tag#v}
file="actions-runner-$os-$ver.tar.gz"
want=$(gh release view "$tag" --repo actions/runner --json body --jq .body |
	sed -n "s/.*<!-- BEGIN SHA $os -->\([0-9a-f]\{64\}\)<!-- END SHA $os -->.*/\1/p")
if [ -z "$want" ]; then
	echo "No hash for $file in the release notes; stopping." >&2
	exit 1
fi
mkdir -p "$dir"
cd "$dir"
if [ ! -x ./run.sh ] || [ "$(cat .version 2>/dev/null)" != "$ver" ]; then
	curl -fsSL -o "$file" "https://github.com/actions/runner/releases/download/$tag/$file"
	got=$(sha256sum "$file" | cut -d' ' -f1)
	if [ "$got" != "$want" ]; then
		echo "The hash of $file does not match its release notes; stopping." >&2
		rm -f "$file"
		exit 1
	fi
	tar xzf "$file"
	rm -f "$file"
	echo "$ver" >.version
fi

remove() {
	t=$(gh api -X POST "repos/$repo/actions/runners/remove-token" --jq .token)
	./config.sh remove --token "$t" >/dev/null 2>&1 || true
}
trap remove INT TERM

token=$(gh api -X POST "repos/$repo/actions/runners/registration-token" --jq .token)
./config.sh --unattended --replace --ephemeral --url "https://github.com/$repo" --token "$token" \
	--name stillboard-display --labels display --work _work >/dev/null
unset token
echo "Runner ready. Approve the hardware gate in the release run now."
./run.sh
