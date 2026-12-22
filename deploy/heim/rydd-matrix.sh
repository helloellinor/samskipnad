#!/bin/bash
# Takes test leftovers out of Matrix. Lines taken out of the log by
# hand are not taken out of the Matrix copy; this does that. Run it on
# heim, in heimtenar:
#
#   bash oppsett/rydd-matrix.sh room UID           an event's room
#   bash oppsett/rydd-matrix.sh message UID EVENT  one message in it
#
# UID is the event's in the log, EVENT a message's id in Matrix
# ("$..."). A room goes out of its group's Space, loses its address,
# and everyone leaves it. It refuses while the event is in the log, or
# when someone other than Samskipnad's own accounts is in the room.
set -euo pipefail
cd ~/utplassering/samskipnad/heimtenar

what=${1:?room or message}
uid=${2:?the uid of the event}
tok=$(grep ^as_token: appservices/samskipnad.yaml | cut -d' ' -f2)
server=$(sed -n 's/^  server_name: //p' zendrite.yaml)
bot="@samskipnad:$server"
log=../nett/grupper.jsonl

esc() { jq -rn --arg s "$1" '$s | @uri'; }

# mx METHOD USER PATH [BODY]: one call, as that user. The token goes
# by a file handle, so it is not in the list of processes.
mx() {
	local url="http://127.0.0.1:8103/_matrix/client/v3$3"
	curl -sS --fail-with-body -X "$1" \
		-H @<(printf 'Authorization: Bearer %s' "$tok") \
		-H 'Content-Type: application/json' \
		${4:+-d "$4"} "$url?user_id=$(esc "$2")"
}

alias="#samskipnad_e_$uid:$server"
room=$(mx GET "$bot" "/directory/room/$(esc "$alias")" | jq -r .room_id)
at="/rooms/$(esc "$room")"
state=$(mx GET "$bot" "$at/state")
pick() { jq -r --arg t "$1" ".[] | select(.type == \$t) | $2" \
	<<< "$state"; }
owner=$(pick m.room.create .sender)
echo "$(pick m.room.name .content.name), $room, made by $owner"

case $what in
message)
	id=${3:?the id of the message}
	mx GET "$owner" "$at/event/$(esc "$id")" |
		jq -r '"\(.sender): \(.content.body // "(already empty)")"'
	mx PUT "$owner" "$at/redact/$(esc "$id")/rydd$(date +%s)" '{}'
	echo
	;;
room)
	# Counted, so that a log jq can't read stops the script here.
	n=$(jq -r --arg u "$uid" \
		'select(.op == "event.put" and .data.uid == $u) | 1' \
		"$log" | wc -l)
	if [ "$n" -gt 0 ]; then
		echo "the event is still in the log"
		exit 1
	fi
	in=$(pick m.room.member \
		'select(.content.membership == "join") | .state_key')
	if grep -vE '^@samskipnad(_[^:]*)?:' <<< "$in"; then
		echo "is in the room: nothing done"
		exit 1
	fi
	space=$(pick m.space.parent .state_key)
	mx PUT "$owner" "/rooms/$(esc "$space")/state/m.space.child/$(
		esc "$room")" '{}'
	mx PUT "$owner" "$at/state/m.room.canonical_alias/" '{}'
	mx DELETE "$owner" "/directory/room/$(esc "$alias")"
	while read -r u; do
		[ "$u" = "$owner" ] || mx POST "$u" "$at/leave" '{}'
	done <<< "$in"
	mx POST "$owner" "$at/leave" '{}'
	echo
	;;
*)
	echo "room or message"
	exit 1
	;;
esac
