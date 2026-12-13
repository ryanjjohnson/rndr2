#!/usr/bin/env bash
# Drive the interactive viewer through a real pseudo-terminal.
#
# Uses script(1) (macOS) to give rndr2 a pty, sends keys one read at a time
# (several keys in one read can overwrite the status line under test), saves
# a frame, quits, and checks the terminal state afterwards: stty settings
# must be exactly what they were before, the alternate screen must be left,
# and the exit code must be 0.
#
# Usage: pty_test.sh [path-to-rndr2]   (default: ./rndr2 or rndr2 on PATH)
set -u

if [[ "$(uname)" != "Darwin" ]]; then
	echo "pty_test: script(1) pty driving is written for macOS; skipping on $(uname)"
	exit 0
fi

BIN=${1:-}
if [[ -z "$BIN" ]]; then
	if [[ -x ./rndr2 ]]; then BIN=./rndr2; else BIN=$(command -v rndr2 || true); fi
fi
if [[ -z "$BIN" || ! -x "$BIN" ]]; then
	echo "pty_test: no rndr2 binary found (pass one as \$1)" >&2
	exit 2
fi

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
cp testdata/crystal.stl "$WORK/model.stl" 2>/dev/null || {
	# fall back to the repo testdata when run from elsewhere
	SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)
	cp "$SCRIPT_DIR/../testdata/crystal.stl" "$WORK/model.stl"
}

TRANSCRIPT="$WORK/session.txt"
BEFORE="$WORK/stty-before.txt"
AFTER="$WORK/stty-after.txt"
SAVED="$WORK/model.stl.rndr.txt"

# Keys, one per read, with deliberate gaps: mode cycle, style cycle, save,
# quit. The stty dumps bracket the program so any un-restored setting shows
# up as a diff. The session cds into $WORK so the saved frame lands there.
(
	sleep 0.6
	printf 'm'   # cycle mode
	sleep 0.4
	printf 'c'   # cycle chars
	sleep 0.4
	printf 'm'
	sleep 0.4
	printf 'c'
	sleep 0.4
	printf 'p'   # save the frame
	sleep 0.6
	printf 'q'   # quit
	sleep 0.5
) | script -q "$TRANSCRIPT" bash -c "
	cd '$WORK' || exit 9
	stty cols 60 rows 20 2>/dev/null
	stty -a > '$BEFORE'
	'$BIN' '$WORK/model.stl'
	echo \"exit=\$?\" >> '$WORK/exit.txt'
	stty -a > '$AFTER'
" > /dev/null 2>&1

fail=0
note() { printf '%s\n' "$*"; }

[[ -s "$TRANSCRIPT" ]] || { note "FAIL: no transcript"; fail=1; }
[[ -s "$BEFORE" ]] || { note "FAIL: no stty baseline"; fail=1; }
[[ -s "$AFTER" ]] || { note "FAIL: no stty after"; fail=1; }

if grep -q 'exit=0' "$WORK/exit.txt" 2>/dev/null; then
	note "ok: quit exited 0"
else
	note "FAIL: exit code not 0: $(cat "$WORK/exit.txt" 2>/dev/null)"
	fail=1
fi

# Terminal state restored: identical stty before and after.
if diff -q "$BEFORE" "$AFTER" > /dev/null 2>&1; then
	note "ok: terminal state restored (stty identical)"
else
	note "FAIL: terminal state differs after the session:"
	diff "$BEFORE" "$AFTER" | head -10
	fail=1
fi

# Alternate screen entered and left. The transcript carries \r line endings.
if tr -d '\r' < "$TRANSCRIPT" | grep -q $'\x1b\[?1049h'; then
	note "ok: alternate screen entered"
else
	note "FAIL: alternate screen not entered"
	fail=1
fi
if tr -d '\r' < "$TRANSCRIPT" | grep -q $'\x1b\[?1049l'; then
	note "ok: alternate screen left"
else
	note "FAIL: alternate screen not left"
	fail=1
fi

# The save key wrote a frame file.
if [[ -s "$SAVED" ]]; then
	lines=$(grep -c '' "$SAVED")
	if (( lines > 0 )); then
		note "ok: save wrote $SAVED ($lines lines)"
	else
		note "FAIL: save wrote an empty file"
		fail=1
	fi
else
	note "FAIL: save did not write $SAVED"
	fail=1
fi

if (( fail )); then
	note "pty_test: FAILED"
	exit 1
fi
note "pty_test: all checks passed"