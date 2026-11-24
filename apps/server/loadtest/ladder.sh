#!/bin/sh
# ladder.sh <prefix> <rate>...: tiap rate satu langkah 60 s, CPU host dicatat lewat SSH ($HOST). Jeda 20 s antar langkah.
p=$1; shift; OUT=${OUT:-/tmp/lt}; mkdir -p "$OUT"
for r in "$@"; do
  ssh "$HOST" 'for i in 1 2 3 4 5 6; do top -bn1 | grep "%Cpu" | head -1; sleep 10; done' >"$OUT/cpu-$p-$r.txt" 2>&1 &
  "$(dirname "$0")/step.sh" "$r" "$p-r$r"
  wait
  echo "  cpu busy max% $(sed -n 's/.* \([0-9.]*\) id,.*/\1/p' "$OUT/cpu-$p-$r.txt" | awk '{print 100-$1}' | sort -n | tail -1)"
  sleep 20
done
