#!/usr/bin/env bash
# night.sh turns a red night into one GitHub issue for each fault. Log text is data: it reaches no command and no title.
# Usage: scripts/night.sh blame LOG GOOD_SHA, in the failed Go test job, with the full history. LOG is the output of
#   go test -json. NIGHT_JOB is the exact job name, GOFLAGS the flags of the job (-race). It runs at most 5 failed
#   tests again, bisects those that fail each time, and writes the fault files to NIGHT_OUT (default night-faults).
#   With "none" as GOOD_SHA it does no bisect.
# Usage: scripts/night.sh report DIR RUN_ID, in the last job, after all others. DIR holds the fault files of all jobs.
set -euo pipefail
self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")

# try runs one test at the current commit: 0 pass, 1 fail, 125 no build (git bisect skips it).
try() {
	# git bisect run sets GIT_DIR. A test that calls git then sees its own folder as the root of the repo.
	unset $(git rev-parse --local-env-vars)
	[ -d "$2" ] || return 0 # a package that does not exist yet has no fault
	go test -count=1 -run '^$' "$2" >/dev/null 2>&1 || return 125
	go test -count=1 -timeout 3m -run "^$1\$" "$2" || return 1
}

blame() {
	out=${NIGHT_OUT:-night-faults} i=0
	mkdir -p "$out"
	out=$(cd "$out" && pwd) root=$PWD head=$(git rev-parse HEAD) mod=$(go list -m) tmp=$(mktemp -d)
	trap 'cd "$root" && git worktree remove --force "$tmp/tree"; rm -rf "$tmp"' EXIT
	jq -R 'fromjson? | objects | select(.Package and .Action)' "$1" >"$tmp/log"
	# A test with no result counts only in a package with no failed test: a panic stops its parallel neighbours too.
	all=$(jq -nr 'def rank: if .Test == null then 2 elif .Action == "fail" then 0 else 1 end;
		[inputs | select(.Action != "output" and (.Test // "" | contains("/") | not))] | group_by(.Package)[]
		| [group_by(.Test)[] | last | select(.Action | IN("pass", "skip", "pause") | not)]
		| (map(rank) | min) as $first | .[] | select(rank == $first)
		| "\(.Package) \(.Test // "?")" | gsub("[^A-Za-z0-9._/~ -]"; "?")' "$tmp/log" | tr -d '\r')
	todo=$(grep -E '^[A-Za-z0-9][^ ?]* (Test|Fuzz)[A-Za-z0-9_]+$' <<<"$all" | head -n 5 || true)
	git worktree add -q --detach "$tmp/tree" HEAD # the bisect must not replace this script while it runs
	cd -P "$tmp/tree"
	while read -r pkg name <&3; do
		[ -n "$name" ] || continue
		dir=.${pkg#"$mod"} red=0 commit='' i=$((i + 1))
		for _ in 1 2 3 4 5; do go test -count=1 -timeout 3m -run "^$name\$" "$dir" || red=$((red + 1)); done
		if [ "$red" -lt 5 ]; then class="flaky, $red of 5 failed again"
		elif ! git merge-base --is-ancestor "$2" HEAD; then class='fails each time; no earlier green commit is known'
		elif ! { git checkout -q "$2" && try "$name" "$dir"; }; then
			class='fails each time, also at the last green commit: look for a cause outside the commits'
		else
			class='fails each time since the bad commit'
			git bisect start "$head" "$2" && git bisect run bash "$self" try "$name" "$dir" ||
				class='fails each time; the first bad commit can be older than this one, because some commits do not build'
			commit=$(git rev-parse -q --verify refs/bisect/bad || true)
			git bisect reset
		fi
		git checkout -qf "$head"
		{
			printf '%s\n' "night: ${pkg#"$mod"/}/ $name" "$NIGHT_JOB" "$commit" "$class"
			echo 'All faults of this job. At most 5 tests get an issue:'
			head -n 50 <<<"$all"
			jq -j --arg p "$pkg" --arg n "$name" 'select(.Action == "output" and .Package == $p
				and (.Test // "" | split("/")[0]) == $n).Output' "$tmp/log" | tail -n 40
		} >"$out/${NIGHT_JOB//[^A-Za-z0-9.-]/-}-$i.txt"
	done 3<<<"$todo"
	printf '%s fault files in %s. All faults of this job:\n%s\n' "$i" "$out" "${all:-none}"
}

# issue TITLE COMMIT <LOG comments on the open issue with this title, or opens one. Each log line is indented and has
# no carriage return: no text in the log can end such a code block.
issue() {
	{
		echo "Job: $name, $url"
		[[ ! $2 =~ ^[0-9a-f]{40}$ ]] || echo "Bad commit: $2"
		echo
		tr -d '\000-\010\013-\032\034-\037\177' | sed -E -e $'s/\033(\\[[0-9;?]*[A-Za-z])?//g' \
			-e 's/([0-9A-Fa-f]{2}[:_-]){5}[0-9A-Fa-f]{2}/XX:XX/g; s#[/\\]+(home|Users)[/\\]+[^/\\ ]+#~#g' \
			-e 's/@/(at)/g; s/^/    /' | cut -c 1-400
	} >"$tmp/body"
	number=$(TITLE=$1 awk -F '\t' '$2 == ENVIRON["TITLE"] { print $1; exit }' "$tmp/open")
	if [ -n "$number" ]; then
		gh issue comment "$number" --body-file "$tmp/body"
	else
		gh label create night 2>/dev/null || true # it exists after the first red night
		new=$(gh issue create --title "$1" --label night --body-file "$tmp/body")
		# The list of GitHub can lag, and the next system can have the same fault.
		printf '%s\t%s\n' "${new##*/}" "$1" >>"$tmp/open"
	fi
}

report() {
	export LC_ALL=C
	tmp=$(mktemp -d) api='repos/{owner}/{repo}'
	trap 'rm -rf "$tmp"' EXIT
	gh api --paginate "$api/issues?state=open&labels=night&per_page=100" |
		jq -r '.[] | [.number, .title] | @tsv' >"$tmp/open"
	plain='^night: [A-Za-z0-9._/~-]+/ (Test|Fuzz)[A-Za-z0-9_]+$'
	jobs=$(gh api --paginate "$api/actions/runs/$2/jobs?per_page=100" | jq -r '.jobs[]
		| select(.conclusion != null and (.conclusion | IN("success", "skipped", "neutral") | not))
		| [.id, .conclusion, (.steps | length), .html_url, .name] | @tsv')
	while IFS=$'\t' read -r id end steps url name <&3; do
		[ -n "$id" ] || continue
		name=${name##* / } found='' log=$api/actions/jobs/$id/logs # a called workflow puts "CALLER / " before the name
		name=${name//[^A-Za-z0-9 .,_\/()+-]/}
		# GitHub gives this result to a job that it found no runner for.
		if [ "$end $steps" = 'cancelled 0' ]; then echo "$name: no runner, no issue" && continue; fi
		for f in "$1"/*.txt "$1"/*/*.txt; do
			[ -f "$f" ] && [ "$(sed -n 2p "$f")" = "$name" ] || continue
			title=$(sed -n 1p "$f")
			[[ $title =~ $plain ]] || continue
			sed 1,3d "$f" | issue "$title" "$(sed -n 3p "$f")"
			found=1
		done
		[ -z "$found" ] || continue
		# A new gh refuses a log with colours without the flag, and an old one does not know the flag.
		# The awk program ends at the last error: the cleanup steps write about 30 lines after it.
		{ gh api --allow-escape-sequences "$log" || gh api "$log" || echo 'GitHub gives no log.'; } 2>/dev/null |
			awk '{ sub(/^[0-9-]+T[0-9:.]+Z /, ""); line[NR] = $0 } /##\[error\]/ { n = NR }
				END { if (!n) n = NR; for (i = n > 40 ? n - 39 : 1; i <= n; i++) print line[i] }' |
			issue "night: $name" ''
	done 3<<<"$jobs"
}

case "${1:-} $#" in
'blame 3' | 'report 3' | 'try 3') "$@" ;;
*) sed -n '2,7s/^# //p' "$0" >&2 && exit 2 ;;
esac
