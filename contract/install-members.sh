#!/bin/sh
# The install's group membership against real accounts, for the contract workflow
# (docs/deploy.md, "Groups for everyone").
#   seed:  as admin, makes user felix (in --admins), user noor and group orgct-third; noor starts in
#          calendars and orgct-third. Run between two installs.
#   check: reads the accounts back: felix in everyone and calendars; noor in everyone and orgct-third,
#          out of calendars; admin and smoke in neither.
# Usage: contract/install-members.sh seed|check [--context C]
set -eu
# shellcheck source=deploy/common.sh
. "$(dirname "$0")/../deploy/common.sh"
usage() { printf 'usage: %s seed|check [--context C]\n' "$0"; }
mode=${1:-}
[ $# -gt 0 ] && shift
parse_args "$@"
make_tmp
load_secret stalwart-admin
ADM=$TMP/stalwart-admin.netrc
EVERYONE=$(k get secret fluyo-groups -o 'jsonpath={.data.everyone}' | base64 -d)

# jmap dies on a failed request; in a pipe its failure would be lost, so each answer is kept first.
accounts() {
  r=$(jmap "$ADM" '[["x:Account/get",{},"0"]]')
  printf '%s' "$r" | jq -c '.methodResponses[0][1].list'
}
id_of() { printf '%s' "$1" | jq -r --arg n "$2" '[.[] | select(.name == $n) | .id][0] // empty'; }

case $mode in
seed)
  a=$(accounts) || exit 1
  cal=$(id_of "$a" calendars)
  [ -n "$cal" ] || die "group calendars is missing; run the install first"
  r=$(jmap "$ADM" '[["x:Domain/get",{"properties":["name"]},"0"]]')
  d=$(printf '%s' "$r" | jq -r --arg d "$DOMAIN" '.methodResponses[0][1].list[] | select(.name == $d) | .id')
  [ -n "$d" ] || die "domain $DOMAIN not found"
  r=$(jmap "$ADM" "$(jq -nc --arg d "$d" '[["x:Account/set",{"create":{"g":{"@type":"Group","name":"orgct-third","domainId":$d}}},"0"]]')")
  third=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].created.g.id')
  pw=$(openssl rand -hex 16)
  jmap "$ADM" "$(jq -nc --arg d "$d" --arg pw "$pw" --arg c "$cal" --arg t "$third" '[["x:Account/set",{"create":{
    "f":{"@type":"User","name":"felix","domainId":$d,"roles":{"@type":"User"},"credentials":{"0":{"@type":"Password","secret":$pw}}},
    "n":{"@type":"User","name":"noor","domainId":$d,"roles":{"@type":"User"},"credentials":{"0":{"@type":"Password","secret":$pw}},
         "memberGroupIds":{($c):true,($t):true}}}},"0"]]')" >/dev/null
  printf 'created: felix, noor (in calendars and orgct-third), group orgct-third\n'
  ;;
check)
  a=$(accounts) || exit 1
  e=$(id_of "$a" "$EVERYONE")
  c=$(id_of "$a" calendars)
  t=$(id_of "$a" orgct-third)
  groups() { printf '%s' "$a" | jq -c --arg n "$1" '[.[] | select(.name == $n) | .memberGroupIds // {} | to_entries[] | select(.value) | .key] | sort'; }
  want() { # want NAME JSON: NAME's groups are exactly JSON (a sorted list of ids)
    got=$(groups "$1")
    [ "$got" = "$2" ] || die "$1 is in $got, want $2"
    printf 'OK    %s is in %s\n' "$1" "$2"
  }
  want felix "$(jq -nc --arg e "$e" --arg c "$c" '[$e,$c] | sort')"
  want noor "$(jq -nc --arg e "$e" --arg t "$t" '[$e,$t] | sort')"
  for n in admin smoke; do
    groups "$n" | jq -e --arg e "$e" --arg c "$c" 'index($e) == null and index($c) == null' >/dev/null ||
      die "$n is in a group of the install"
    printf 'OK    %s is in neither group\n' "$n"
  done
  ;;
*) usage >&2; exit 2 ;;
esac
