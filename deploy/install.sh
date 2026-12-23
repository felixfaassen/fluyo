#!/bin/sh
# Installs or updates one local Fluyo instance in namespace fluyo; a second run changes nothing.
# Usage and flags: sh deploy/install.sh --help. Runbook: docs/deploy.md.
set -eu
# shellcheck source=deploy/common.sh
. "$(dirname "$0")/common.sh"
parse_args "$@"
for tool in kubectl curl jq openssl; do
  command -v "$tool" >/dev/null || die "$tool is required"
done
make_tmp

# 0. A dev build runs the API image `make image` built on this machine: kind needs it loaded;
# Rancher Desktop runs images from its own docker (or nerdctl k8s.io) store directly. An image
# imported into the cluster's own runtime (k3s: k3s ctr images import) shows in a node's images.
IMAGE=$(sed -n 's/^ *image: *\(ghcr\.io\/felixfaassen\/fluyo:.*\)$/\1/p' "$(dirname "$0")/fluyo/fluyo.yaml")
case $IMAGE in
  *:dev)
    case $CONTEXT in
      kind-*) kind load docker-image "$IMAGE" --name "${CONTEXT#kind-}" ;;
      *) docker image inspect "$IMAGE" >/dev/null 2>&1 || nerdctl -n k8s.io image inspect "$IMAGE" >/dev/null 2>&1 ||
        kubectl --context "$CONTEXT" get nodes -o 'jsonpath={.items[*].status.images[*].names[*]}' 2>/dev/null |
        tr ' ' '\n' | grep -qxF "$IMAGE" ||
        die "dev build: image $IMAGE not found; run: make image" ;;
    esac
    ;;
esac

# 1. Manifests (Kustomize is built into kubectl). With the drive on, deploy/drive/ adds its volume
# and switches it on in the API; a volume fluyo-drive from an earlier run keeps it on. A volume
# being deleted counts as gone: this run takes it out of the API, so Kubernetes can remove it.
# Only an answer from the cluster decides: not found (also before the first install, without the
# namespace) means no volume, any other error stops the install with the drive as it was.
VOLUME=$(k get pvc fluyo-drive --ignore-not-found -o 'jsonpath={.metadata.name}:{.metadata.deletionTimestamp}') ||
  die "cannot read volume fluyo-drive; the drive stays as it was"
case $VOLUME in
  '') ;;
  fluyo-drive:)
    if [ "$DRIVE" = no ]; then
      DRIVE=yes
      printf 'unchanged: drive on (volume fluyo-drive exists)\n'
    fi
    ;;
  *)
    [ "$DRIVE" = no ] || die "volume fluyo-drive is being deleted; run again with --drive once it is gone"
    printf 'changed: drive off (volume fluyo-drive is being deleted)\n'
    ;;
esac
if [ "$DRIVE" = yes ]; then
  kubectl --context "$CONTEXT" apply -k "$(dirname "$0")/drive"
else
  kubectl --context "$CONTEXT" apply -k "$(dirname "$0")"
fi

# 1b. Browser editing: Collabora Online from deploy/collabora/, on with --documents, removed with
# --no-documents; without either it stays as it is, on while Deployment collabora exists. It keeps
# no data, so switching it off loses nothing. As with the drive, only an answer from the cluster decides.
EDITOR=$(k get deploy collabora --ignore-not-found -o 'jsonpath={.metadata.name}') ||
  die "cannot read deployment collabora; documents stay as they were"
ASKED=$DOCUMENTS
if [ "$DOCUMENTS" = keep ]; then
  if [ -n "$EDITOR" ]; then
    DOCUMENTS=yes
    printf 'unchanged: documents on (deployment collabora exists)\n'
  else
    DOCUMENTS=no
  fi
fi
DOCUMENTS_URL=
WOPI_URL=
if [ "$DOCUMENTS" = yes ]; then
  out=$(kubectl --context "$CONTEXT" apply -k "$(dirname "$0")/collabora")
  printf '%s\n' "$out"
  # Collabora reads its settings at start: a change restarts it.
  case $out in *"configmap/collabora-config configured"*) k rollout restart deploy/collabora ;; esac
  # The Service as the API reaches it; fluyo serve reads the WOPI discovery there.
  DOCUMENTS_URL=http://collabora:9980
  # The API as Collabora reaches it, for every WOPISrc: aliasgroup1 in deploy/collabora/collabora.yaml.
  WOPI_URL=http://fluyo:8080
elif [ -n "$EDITOR" ] || [ "$ASKED" = no ]; then
  # --ignore-not-found: also clears what is left after a Deployment removed by hand, and goes on
  # when part of it is gone already.
  kubectl --context "$CONTEXT" delete -k "$(dirname "$0")/collabora" --ignore-not-found
  [ -z "$EDITOR" ] || printf 'changed: documents off\n'
fi

# 2. Secrets: generated once, never overwritten.
ensure_secret stalwart-admin admin
# The recovery admin only bootstraps the regular admin and is unset again below. Its key is the
# env var name, value `recovery:<password>`, so `kubectl set env --from` can reference it.
if k get secret stalwart-recovery >/dev/null 2>&1; then
  printf 'unchanged: secret/stalwart-recovery\n'
else
  { printf 'recovery:'; openssl rand -hex 24 | tr -d '\n'; } >"$TMP/new.env"
  k create secret generic stalwart-recovery --from-file=STALWART_RECOVERY_ADMIN="$TMP/new.env" >/dev/null
  printf 'created: secret/stalwart-recovery\n'
fi

# The address of the group of everyone ends in a random suffix, made once and kept in Secret
# fluyo-groups, so nobody outside can guess it (docs/deploy.md, "Groups for everyone").
if k get secret fluyo-groups >/dev/null 2>&1; then
  printf 'unchanged: secret/fluyo-groups\n'
else
  k create secret generic fluyo-groups --from-literal=everyone="everyone-$(openssl rand -hex 8)" >/dev/null
  printf 'created: secret/fluyo-groups\n'
fi
EVERYONE=$(k get secret fluyo-groups -o 'jsonpath={.data.everyone}' | base64 -d)
case $EVERYONE in everyone-?*) ;; *) die "secret fluyo-groups has no group name in key everyone" ;; esac
CALENDARS=calendars

# 3. Instance settings read by the Deployment; a change restarts the pod.
cm=$(k create configmap stalwart-instance --from-literal=STALWART_PUBLIC_URL="$PUBLIC_URL" \
  --dry-run=client -o yaml | k apply -f -)
printf '%s\n' "$cm"
case $cm in *configured) k rollout restart deploy/stalwart ;; esac
# The API reaches Stalwart's public host:port on the Service (see deploy/fluyo/fluyo.yaml).
# The API finds the two groups by these addresses (fluyo serve --everyone-group, --calendars-group).
# FLUYO_DOCUMENTS_URL is Collabora for fluyo serve --documents-url, FLUYO_WOPI_URL the API as
# Collabora reaches it (--wopi-url); both empty with documents off.
cm=$(k create configmap fluyo-instance --from-literal=FLUYO_CONNECT="$PUBLIC_HOST:$HTTPS_PORT:stalwart:443" \
  --from-literal=FLUYO_EVERYONE_GROUP="$EVERYONE@$DOMAIN" --from-literal=FLUYO_CALENDARS_GROUP="$CALENDARS@$DOMAIN" \
  --from-literal=FLUYO_DOCUMENTS_URL="$DOCUMENTS_URL" --from-literal=FLUYO_WOPI_URL="$WOPI_URL" --dry-run=client -o yaml | k apply -f -)
printf '%s\n' "$cm"
# Step 12 restarts the API once: two restarts within a second are refused by kubectl.
RESTART_API=no
case $cm in *configured) RESTART_API=yes ;; esac
wait_ready

# 4. Credentials: the regular admin when it can log in, else the recovery admin (first run).
load_secret stalwart-admin
k get secret stalwart-recovery -o 'jsonpath={.data.STALWART_RECOVERY_ADMIN}' | base64 -d | cut -d: -f2- >"$TMP/stalwart-recovery.pw"
write_netrc stalwart-recovery recovery
recovery_set() { k get deploy stalwart -o 'jsonpath={.spec.template.spec.containers[0].env[*].name}' | grep -q STALWART_RECOVERY_ADMIN; }
if logged_in "$TMP/stalwart-admin.netrc" admin; then
  AUTH=$TMP/stalwart-admin.netrc
else
  if ! recovery_set; then
    k set env deploy/stalwart --from=secret/stalwart-recovery --keys=STALWART_RECOVERY_ADMIN
    wait_ready
  fi
  logged_in "$TMP/stalwart-recovery.netrc" recovery || die "neither admin nor recovery admin can log in"
  AUTH=$TMP/stalwart-recovery.netrc
fi

# 5. Domain with automatic DKIM management.
# Two steps throughout: in `x=$(jmap … | jq …)` the pipeline would hide a failed jmap.
r=$(jmap "$AUTH" '[["x:Domain/get",{"properties":["name","dkimManagement"]},"0"]]')
dom=$(printf '%s' "$r" | jq -c --arg d "$DOMAIN" '.methodResponses[0][1].list[] | select(.name == $d)')
if [ -z "$dom" ]; then
  r=$(jmap "$AUTH" "$(jq -nc --arg d "$DOMAIN" \
    '[["x:Domain/set",{"create":{"d":{"name":$d,"dkimManagement":{"@type":"Automatic"}}}},"0"]]')")
  DOMAIN_ID=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].created.d.id')
  printf 'created: domain %s\n' "$DOMAIN"
else
  DOMAIN_ID=$(printf '%s' "$dom" | jq -r '.id')
  if [ "$(printf '%s' "$dom" | jq -r '.dkimManagement["@type"]')" != Automatic ]; then
    jmap "$AUTH" "$(jq -nc --arg id "$DOMAIN_ID" \
      '[["x:Domain/set",{"update":{($id):{"dkimManagement":{"@type":"Automatic"}}}},"0"]]')" >/dev/null
    printf 'changed: domain %s DKIM management\n' "$DOMAIN"
  else
    printf 'unchanged: domain %s\n' "$DOMAIN"
  fi
fi

reload=no

# 6. Server hostname and default domain.
r=$(jmap "$AUTH" '[["x:SystemSettings/get",{"ids":["singleton"],"properties":["defaultHostname","defaultDomainId"]},"0"]]')
cur=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].list[0] | "\(.defaultHostname // "")/\(.defaultDomainId // "")"')
if [ "$cur" = "$HOST/$DOMAIN_ID" ]; then
  printf 'unchanged: hostname %s\n' "$HOST"
else
  jmap "$AUTH" "$(jq -nc --arg h "$HOST" --arg id "$DOMAIN_ID" \
    '[["x:SystemSettings/set",{"update":{"singleton":{"defaultHostname":$h,"defaultDomainId":$id}}},"0"]]')" >/dev/null
  printf 'changed: hostname %s\n' "$HOST"
  reload=yes
fi

# 7. Log to standard output only, so kubectl logs shows it.
r=$(jmap "$AUTH" '[["x:Tracer/get",{},"0"]]')
tracers=$(printf '%s' "$r" | jq -c '.methodResponses[0][1].list')
others=$(printf '%s' "$tracers" | jq -c '[.[] | select(.["@type"] != "Stdout") | .id]')
stdout=$(printf '%s' "$tracers" | jq '[.[] | select(.["@type"] == "Stdout" and .enable)] | length')
if [ "$stdout" -eq 0 ]; then
  jmap "$AUTH" '[["x:Tracer/set",{"create":{"t":{"@type":"Stdout","level":"info","ansi":false,"enable":true}}},"0"]]' >/dev/null
  printf 'created: tracer Stdout\n'
  reload=yes
fi
if [ "$others" != "[]" ]; then
  jmap "$AUTH" "[[\"x:Tracer/set\",{\"destroy\":$others},\"0\"]]" >/dev/null
  printf 'removed: tracers %s\n' "$others"
  reload=yes
fi
[ "$stdout" -eq 0 ] || [ "$others" != "[]" ] || printf 'unchanged: tracer Stdout\n'

# 7b. Calendars: colleagues find each other's principal by address (Fluyo's find-free-time looks a
# colleague up with Principal/query), and the answer links in invitations point at the public URL
# instead of the server hostname (docs/architecture.md, Calendar and contacts).
RSVP_URL="$PUBLIC_URL/calendar/rsvp"
r=$(jmap "$AUTH" '[["x:Sharing/get",{"ids":["singleton"],"properties":["allowDirectoryQueries"]},"0"]]')
if [ "$(printf '%s' "$r" | jq -r '.methodResponses[0][1].list[0].allowDirectoryQueries')" = true ]; then
  printf 'unchanged: directory queries\n'
else
  jmap "$AUTH" '[["x:Sharing/set",{"update":{"singleton":{"allowDirectoryQueries":true}}},"0"]]' >/dev/null
  printf 'changed: directory queries on\n'
  reload=yes
fi
r=$(jmap "$AUTH" '[["x:CalendarScheduling/get",{"ids":["singleton"],"properties":["httpRsvpUrl"]},"0"]]')
if [ "$(printf '%s' "$r" | jq -r '.methodResponses[0][1].list[0].httpRsvpUrl // ""')" = "$RSVP_URL" ]; then
  printf 'unchanged: RSVP URL %s\n' "$RSVP_URL"
else
  jmap "$AUTH" "$(jq -nc --arg u "$RSVP_URL" '[["x:CalendarScheduling/set",{"update":{"singleton":{"httpRsvpUrl":$u}}},"0"]]')" >/dev/null
  printf 'changed: RSVP URL %s\n' "$RSVP_URL"
  reload=yes
fi

if [ "$reload" = yes ]; then
  jmap "$AUTH" '[["x:Action/set",{"create":{"r":{"@type":"ReloadSettings"}}},"0"]]' >/dev/null
  printf 'reloaded: settings\n'
fi

# 8. The regular admin (account `admin`, role Admin), password from Secret stalwart-admin.
if [ "$AUTH" != "$TMP/stalwart-admin.netrc" ]; then
  r=$(jmap "$AUTH" '[["x:Account/get",{"properties":["name"]},"0"]]')
  admin_id=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].list[] | select(.name == "admin") | .id')
  if [ -z "$admin_id" ]; then
    jmap "$AUTH" "$(jq -nc --arg d "$DOMAIN_ID" --rawfile pw "$TMP/stalwart-admin.pw" \
      '[["x:Account/set",{"create":{"a":{"@type":"User","name":"admin","domainId":$d,"roles":{"@type":"Admin"},
        "credentials":{"0":{"@type":"Password","secret":$pw}}}}},"0"]]')" >/dev/null
    printf 'created: account admin\n'
  else
    # The account exists but its password differs from the Secret: the Secret wins.
    jmap "$AUTH" "$(jq -nc --arg id "$admin_id" --rawfile pw "$TMP/stalwart-admin.pw" \
      '[["x:Account/set",{"update":{($id):{"roles":{"@type":"Admin"},
        "credentials":{"0":{"@type":"Password","secret":$pw}}}}},"0"]]')" >/dev/null
    printf 'changed: account admin password from secret/stalwart-admin\n'
  fi
  logged_in "$TMP/stalwart-admin.netrc" admin || die "the new admin cannot log in; the recovery admin stays set"
fi

# 9. Unset the recovery admin once the regular admin works.
if recovery_set; then
  k set env deploy/stalwart STALWART_RECOVERY_ADMIN-
  wait_ready
fi
logged_in "$TMP/stalwart-admin.netrc" admin || die "admin cannot log in after removing the recovery admin"

# 9b. The organisation's groups (docs/deploy.md, "Groups for everyone"): everyone-<suffix> holds
# every person, and each person's default calendar is shared with it as the Admin page sets;
# calendars holds the Fluyo admins (--admins in deploy/fluyo/fluyo.yaml), who edit the calendars
# shared with everyone. Neither takes mail: mail to them is refused at RCPT TO. Membership changes
# only by patch, one group at a time, so every other group a person is in stays.
ADM=$TMP/stalwart-admin.netrc
ADMINS=$(sed -n 's/^ *- --admins=//p' "$(dirname "$0")/fluyo/fluyo.yaml")
NO_MAIL='{"@type":"Merge","enabledPermissions":{},"disabledPermissions":{"emailReceive":true,"emailSend":true}}'
r=$(jmap "$ADM" '[["x:Account/get",{},"0"]]')
accounts=$(printf '%s' "$r" | jq -c '.methodResponses[0][1].list')
# ensure_group NAME: makes the group NAME once and turns its mail off; sets GID to its id.
ensure_group() {
  g=$(printf '%s' "$accounts" | jq -c --arg n "$1" '[.[] | select(.["@type"] == "Group" and .name == $n)][0] // empty')
  if [ -z "$g" ]; then
    r=$(jmap "$ADM" "$(jq -nc --arg n "$1" --arg d "$DOMAIN_ID" \
      '[["x:Account/set",{"create":{"g":{"@type":"Group","name":$n,"domainId":$d}}},"0"]]')")
    GID=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].created.g.id')
    printf 'created: group %s\n' "$1"
  else
    GID=$(printf '%s' "$g" | jq -r '.id')
    printf 'unchanged: group %s\n' "$1"
  fi
  if [ "$(printf '%s' "$g" | jq -r '.permissions.disabledPermissions // {} | .emailReceive == true and .emailSend == true')" = true ]; then
    printf 'unchanged: group %s takes no mail\n' "$1"
  else
    jmap "$ADM" "$(jq -nc --arg id "$GID" --argjson p "$NO_MAIL" '[["x:Account/set",{"update":{($id):{"permissions":$p}}},"0"]]')" >/dev/null
    printf 'changed: group %s takes no mail\n' "$1"
  fi
}
ensure_group "$EVERYONE"
EVERYONE_ID=$GID
ensure_group "$CALENDARS"
CALENDARS_ID=$GID
# Every User account but the administrator and the smoke test's joins everyone; the members of
# calendars are the admins, no one else. The patch names only what changes.
patch=$(printf '%s' "$accounts" | jq -c --arg e "$EVERYONE_ID" --arg c "$CALENDARS_ID" --arg admins "$ADMINS" '
  ($admins | ascii_downcase | split(",") | map(gsub("^\\s+|\\s+$"; "")) | map(select(. != ""))) as $a |
  reduce (.[] | select(.["@type"] == "User" and .name != "admin" and .name != "smoke")) as $u ({};
    ($u.memberGroupIds // {}) as $g |
    ((if $g[$e] then {} else {("memberGroupIds/" + $e): true} end) +
     (if ($a | index($u.name | ascii_downcase)) != null
      then (if $g[$c] then {} else {("memberGroupIds/" + $c): true} end)
      else (if $g[$c] then {("memberGroupIds/" + $c): null} else {} end) end)) as $p |
    if ($p | length) > 0 then . + {($u.id): $p} else . end)')
if [ "$patch" = "{}" ]; then
  printf 'unchanged: group members\n'
else
  jmap "$ADM" "$(jq -nc --argjson u "$patch" '[["x:Account/set",{"update":$u},"0"]]')" >/dev/null
  printf 'changed: group members of %s accounts\n' "$(printf '%s' "$patch" | jq 'length')"
fi

# 10. TLS certificate for HTTPS, IMAP and SMTP submission from a local CA (see make_cert), so the
# CLI, the API and a browser can trust it. Kept until it nears its end or misses a name; then CA
# and leaf are replaced together, as the CA key is gone.
k get secret fluyo-tls -o 'jsonpath={.data.tls\.crt}' 2>/dev/null | base64 -d >"$TMP/tls.crt"
if needs_cert "$TMP/tls.crt"; then
  make_cert
  k delete secret fluyo-tls --ignore-not-found >/dev/null
  k create secret generic fluyo-tls --from-file=tls.crt="$TMP/tls.crt" --from-file=tls.key="$TMP/tls.key" \
    --from-file=ca.crt="$TMP/ca.crt" >/dev/null
  printf 'created: secret/fluyo-tls for %s, %s and 127.0.0.1\n' "$PUBLIC_HOST" "$HOST"
else
  k get secret fluyo-tls -o 'jsonpath={.data.tls\.key}' | base64 -d >"$TMP/tls.key"
  k get secret fluyo-tls -o 'jsonpath={.data.ca\.crt}' | base64 -d >"$TMP/ca.crt"
  printf 'unchanged: secret/fluyo-tls\n'
fi
# The CA certificate is public: the CLI reads it from here (`fluyo login`), the API mounts it.
cm=$(k create configmap fluyo-ca --from-file=ca.crt="$TMP/ca.crt" --dry-run=client -o yaml | k apply -f -)
printf '%s\n' "$cm"
case $cm in *configured) RESTART_API=yes ;; esac
certs=$(jmap "$TMP/stalwart-admin.netrc" '[["x:Certificate/get",{},"0"],
  ["x:SystemSettings/get",{"ids":["singleton"],"properties":["defaultCertificateId"]},"1"]]')
cert_id=$(printf '%s' "$certs" | jq -r --rawfile c "$TMP/tls.crt" '.methodResponses[0][1].list[] |
  select((.certificate.value // "" | gsub("\\s"; "")) == ($c | gsub("\\s"; ""))) | .id' | head -n 1)
default_id=$(printf '%s' "$certs" | jq -r '.methodResponses[1][1].list[0].defaultCertificateId // ""')
reload=no
if [ -z "$cert_id" ]; then
  r=$(jmap "$TMP/stalwart-admin.netrc" "$(jq -nc --rawfile c "$TMP/tls.crt" --rawfile key "$TMP/tls.key" \
    '[["x:Certificate/set",{"create":{"c":{"certificate":{"@type":"Text","value":$c},
      "privateKey":{"@type":"Text","secret":$key}}}},"0"]]')")
  cert_id=$(printf '%s' "$r" | jq -r '.methodResponses[0][1].created.c.id')
  printf 'created: certificate %s\n' "$cert_id"
  reload=yes
fi
if [ "$default_id" != "$cert_id" ]; then
  jmap "$TMP/stalwart-admin.netrc" "$(jq -nc --arg id "$cert_id" \
    '[["x:SystemSettings/set",{"update":{"singleton":{"defaultCertificateId":$id}}},"0"]]')" >/dev/null
  printf 'changed: default certificate %s\n' "$cert_id"
  reload=yes
fi
# Earlier certificates of this install (replaced on renewal) go; any other certificate stays.
old=$(printf '%s' "$certs" | jq -c --arg id "$cert_id" \
  '[.methodResponses[0][1].list[]? | select(.id != $id and ((.issuer // "") | test("Fluyo local CA"))) | .id]')
if [ "$old" != "[]" ]; then
  jmap "$TMP/stalwart-admin.netrc" "[[\"x:Certificate/set\",{\"destroy\":$old},\"0\"]]" >/dev/null
  printf 'removed: certificates %s\n' "$old"
fi
if [ "$reload" = yes ]; then
  jmap "$TMP/stalwart-admin.netrc" '[["x:Action/set",{"create":{"r":{"@type":"ReloadTlsCertificates"}}},"0"]]' >/dev/null
  printf 'reloaded: certificates\n'
else
  printf 'unchanged: certificate %s\n' "$cert_id"
fi

# 11. Manual steps from the engine release notes, each run once per instance; ConfigMap
# fluyo-steps records the done ones. A fresh server would not need them, and they do no harm there.
k get configmap fluyo-steps >/dev/null 2>&1 || k create configmap fluyo-steps >/dev/null
once() { # once KEY COMMAND...: runs COMMAND unless KEY is recorded as done
  key=$1
  shift
  if [ "$(k get configmap fluyo-steps -o "jsonpath={.data.$key}")" = "done" ]; then
    printf 'unchanged: step %s\n' "$key"
  else
    "$@" >/dev/null
    k patch configmap fluyo-steps --type merge -p "{\"data\":{\"$key\":\"done\"}}" >/dev/null
    printf 'done: step %s\n' "$key"
  fi
}
# Stalwart v1.2.2: update the spam filter rules (the task fetches them from GitHub).
once stalwart-v1-2-2-spam-rules jmap "$TMP/stalwart-admin.netrc" \
  '[["x:Task/set",{"create":{"t":{"@type":"SpamFilterMaintenance","maintenanceType":"updateRules"}}},"0"]]'

# 12. The Fluyo API, restarted once when its configmaps changed above. A dev image keeps its tag
# across rebuilds, so restart it to run the latest one.
case $IMAGE in *:dev) RESTART_API=yes ;; esac
[ "$RESTART_API" = no ] || k rollout restart deploy/fluyo
wait_fluyo
# Collabora's first start pulls a large image and copies its document template.
if [ "$DOCUMENTS" = yes ]; then
  k rollout status deploy/collabora --timeout=600s >/dev/null ||
    die "Collabora not ready; see: kubectl --context $CONTEXT -n $NS logs deploy/collabora"
fi

printf 'ready: %s, API %s (admin password: secret/stalwart-admin in namespace %s)\n' "$PUBLIC_URL" "$FLUYO_API" "$NS"
