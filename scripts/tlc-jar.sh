# tlc-jar.sh is sourced by tlc.sh and tlc-walks.sh. It sets jar to the pinned tla2tools.jar, downloads it once
# and stops the script unless it has the pinned SHA-256: java never runs a jar that fails the check.
# TLA_DIR sets the folder of the jar (default ~/.local/share/tla).

# 1.7.4 is the newest stable release. The 1.8.0 pre-release jar is built again in place, so its hash moves.
ver=1.7.4
sum=936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88
dir=${TLA_DIR:-$HOME/.local/share/tla}
jar=$dir/tla2tools.jar

pinned() { echo "$sum  $1" | sha256sum -c --quiet -; }

# A download gets its name only after the check, so a bad one never stays.
if [ ! -f "$jar" ]; then
	mkdir -p "$dir"
	curl -fsSL -o "$jar.part" "https://github.com/tlaplus/tlaplus/releases/download/v$ver/tla2tools.jar"
	if ! pinned "$jar.part"; then
		rm -f "$jar.part"
		echo "tlc-jar.sh: the download does not have the pinned SHA-256" >&2
		exit 1
	fi
	mv "$jar.part" "$jar"
fi
if ! pinned "$jar"; then
	echo "tlc-jar.sh: $jar does not have the pinned SHA-256; delete it and run again" >&2
	exit 1
fi
