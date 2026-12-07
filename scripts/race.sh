#!/usr/bin/env bash
# Fires N simultaneous booking requests for the SAME seat and counts the outcomes.
# Expected: exactly one 201 (Created) and N-1 409 (seats_unavailable).
# Usage: scripts/race.sh [API_URL] [SHOW_ID] [SEAT] [N]
API=${1:-http://localhost:8080}
SHOW=${2:-1}
SEAT=${3:-J10}
N=${4:-40}

tmp=$(mktemp)
for i in $(seq 1 "$N"); do
  curl -s -o /dev/null -w "%{http_code}\n" -X POST "$API/api/shows/$SHOW/bookings" \
    -H 'Content-Type: application/json' \
    -d "{\"name\":\"Racer $i\",\"phone\":\"90000000$(printf %02d $((i % 100)))\",\"seats\":[\"$SEAT\"]}" >> "$tmp" &
done
wait
echo "Results for $N concurrent requests for seat $SEAT on show $SHOW:"
sort "$tmp" | uniq -c | sed 's/^/  /'
rm -f "$tmp"
