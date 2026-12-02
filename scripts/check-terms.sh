#!/bin/sh
# Fails when a tracked file uses a stream name Fluyo does not use. docs/research/ compares products
# and may name them. Fluyo's names: Inbox, New senders, Updates, Receipts, To reply, Keep, Remind me.
cd "$(dirname "$0")/.." || exit 2
if git grep -n -I -i -E \
	-e 'imbox' \
	-e 'screener' -e 'screen-sender' -e '/senders/screen' \
	-e 'paper ?trail' \
	-e 'reply[ -]?later' \
	-e 'set[ -]?aside' \
	-e 'bubble ?up' \
	-e '["'\''`]feed["'\''`]' -e '/feed\b' -e '\bfeed\|' -e '\|feed\b' -e '\bthe feed\b' \
	-e 'mail\.feed\b' -e '\(feed\)' -e '\bfeed (stream|delivery)\b' \
	-- . ':!docs/research' ':!scripts/check-terms.sh'; then
	echo "check-terms: use Fluyo's own stream names (see scripts/check-terms.sh)" >&2
	exit 1
fi
