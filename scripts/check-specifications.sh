#!/bin/sh
cd "$(dirname -- "$0")/.." || exit 1

awk '
function judge() {
	if (kind == "http.frames") {
		reads++
		if (!sampled && !(before == "http.frames" && before_stream == stream)) {
			printf "%s:%d: %s %s reads the stream %s once, right after a step that read something else: a frame still on its way is missed. Read it just before with eventually, for a frame sent after the ones this step claims\n", file, line, scenario, step, stream
			bad++
		}
	}
	if (kind != "") {
		before = kind
		before_stream = stream
	}
	kind = ""
	stream = ""
	sampled = 0
}
FNR == 1 { judge(); before = "" ; file = FILENAME }
/^  - id: / { judge(); before = ""; scenario = $3; next }
/^    [a-z_]+:/ { judge(); before = ""; next }
/^      - id: / { judge(); step = $3; line = FNR; next }
/^        do: / { kind = $2; next }
/^        on: / { stream = $2; next }
/^        (eventually|consistently): / { sampled = 1; next }
END {
	judge()
	if (reads == 0) {
		print "no http.frames step found, so nothing was checked"
		exit 1
	}
	if (bad) {
		printf "%d problem(s): .claude/rules/proctor.md, Streams, says how to read a stream\n", bad
		exit 1
	}
	printf "Each of the %d reads of an event stream samples it or follows a read that did.\n", reads
}' proctor/specs/*.yaml
