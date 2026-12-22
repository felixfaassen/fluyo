//go:build contract

package contract

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/felixfaassen/fluyo/internal/jmap"
	"github.com/felixfaassen/fluyo/internal/oidc"
)

// TestAppPasswordProbe logs which permissions a token with oidc.WebScopes may grant an app password.
func TestAppPasswordProbe(t *testing.T) {
	hc := httpClient(t, instanceTLS(t))
	name := "approbe-" + randHex(3)
	pw := createAccount(t, hc, adminAuth(t), name)
	secTok, _ := loginScope(t, hc, name, pw, "", oidc.WebScopes)
	jc := &jmap.Client{HTTP: hc, Server: base, Token: secTok}
	ctx := context.Background()
	// Stalwart limits requests per client: pace them, and wait out a 429 as long as it asks.
	slow := func(f func() ([]json.RawMessage, error)) ([]json.RawMessage, error) {
		for {
			time.Sleep(400 * time.Millisecond)
			res, err := f()
			var busy *jmap.RateLimited
			if errors.As(err, &busy) {
				time.Sleep(busy.After + time.Second)
				continue
			}
			return res, err
		}
	}
	var ok, refused []string
	for _, p := range []string{"emailSend", "emailReceive", "calendarSchedulingSend", "calendarSchedulingReceive", "imapAuthenticate", "imapAclGet", "imapAclSet", "imapAppend", "imapCapability", "imapCopy", "imapCreate", "imapDelete", "imapEnable", "imapExamine", "imapExpunge", "imapFetch", "imapId", "imapIdle", "imapList", "imapListRights", "imapLsub", "imapMetadataGet", "imapMetadataPrivate", "imapMetadataSet", "imapMove", "imapMyRights", "imapNamespace", "imapRename", "imapSearch", "imapSelect", "imapSort", "imapStatus", "imapStore", "imapSubscribe", "imapThread", "pop3Authenticate", "pop3Dele", "pop3List", "pop3Retr", "pop3Stat", "pop3Uidl", "sieveAuthenticate", "sieveCheckScript", "sieveDeleteScript", "sieveGetScript", "sieveHaveSpace", "sieveListScripts", "sievePutScript", "sieveRenameScript", "sieveSetActive", "davCalAcl", "davCalCopy", "davCalDelete", "davCalFreeBusyQuery", "davCalGet", "davCalLock", "davCalMkCol", "davCalMove", "davCalMultiGet", "davCalPropFind", "davCalPropPatch", "davCalPut", "davCalQuery", "davCardAcl", "davCardCopy", "davCardDelete", "davCardGet", "davCardLock", "davCardMkCol", "davCardMove", "davCardMultiGet", "davCardPropFind", "davCardPropPatch", "davCardPut", "davCardQuery", "davPrincipalAcl", "davPrincipalList", "davPrincipalMatch", "davPrincipalSearch", "davPrincipalSearchPropSet", "davSyncCollection", "davExpandProperty", "jmapCoreEcho", "jmapBlobCopy", "jmapBlobGet", "jmapBlobLookup", "jmapBlobUpload", "jmapQuotaChanges", "jmapQuotaGet", "jmapQuotaQuery", "jmapQuotaQueryChanges", "jmapPrincipalChanges", "jmapPrincipalGet", "jmapPrincipalGetAvailability", "jmapPrincipalQuery", "jmapPrincipalQueryChanges", "jmapPushSubscriptionCreate", "jmapPushSubscriptionDestroy", "jmapPushSubscriptionGet", "jmapPushSubscriptionUpdate", "jmapEmailChanges", "jmapEmailCopy", "jmapEmailCreate", "jmapEmailDestroy", "jmapEmailGet", "jmapEmailImport", "jmapEmailParse", "jmapEmailQuery", "jmapEmailQueryChanges", "jmapEmailUpdate", "jmapMailboxChanges", "jmapMailboxCreate", "jmapMailboxDestroy", "jmapMailboxGet", "jmapMailboxQuery", "jmapMailboxQueryChanges", "jmapMailboxUpdate", "jmapThreadChanges", "jmapThreadGet", "jmapSearchSnippetGet", "jmapIdentityChanges", "jmapIdentityCreate", "jmapIdentityDestroy", "jmapIdentityGet", "jmapIdentityUpdate", "jmapEmailSubmissionChanges", "jmapEmailSubmissionCreate", "jmapEmailSubmissionDestroy", "jmapEmailSubmissionGet", "jmapEmailSubmissionQuery", "jmapEmailSubmissionQueryChanges", "jmapEmailSubmissionUpdate", "jmapVacationResponseCreate", "jmapVacationResponseDestroy", "jmapVacationResponseGet", "jmapVacationResponseUpdate", "jmapSieveScriptCreate", "jmapSieveScriptDestroy", "jmapSieveScriptGet", "jmapSieveScriptQuery", "jmapSieveScriptUpdate", "jmapSieveScriptValidate", "jmapCalendarChanges", "jmapCalendarCreate", "jmapCalendarDestroy", "jmapCalendarGet", "jmapCalendarUpdate", "jmapCalendarEventChanges", "jmapCalendarEventCopy", "jmapCalendarEventCreate", "jmapCalendarEventDestroy", "jmapCalendarEventGet", "jmapCalendarEventParse", "jmapCalendarEventQuery", "jmapCalendarEventQueryChanges", "jmapCalendarEventUpdate", "jmapParticipantIdentityChanges", "jmapParticipantIdentityCreate", "jmapParticipantIdentityDestroy", "jmapParticipantIdentityGet", "jmapParticipantIdentityUpdate", "jmapContactCardChanges", "jmapContactCardCopy", "jmapContactCardCreate", "jmapContactCardDestroy", "jmapContactCardGet", "jmapContactCardParse", "jmapContactCardQuery", "jmapContactCardQueryChanges", "jmapContactCardUpdate", "jmapAddressBookChanges", "jmapAddressBookCreate", "jmapAddressBookDestroy", "jmapAddressBookGet", "jmapAddressBookUpdate"} {
		res, err := slow(func() ([]json.RawMessage, error) {
			return jc.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"create": map[string]any{"a": map[string]any{
				"description": "probe " + p, "permissions": map[string]any{"@type": "Replace", "permissions": map[string]bool{"authenticate": true, p: true}}}}}, "0"})
		})
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		var s struct {
			Created    map[string]struct{ ID string } `json:"created"`
			NotCreated map[string]json.RawMessage     `json:"notCreated"`
		}
		_ = json.Unmarshal(res[0], &s)
		if id := s.Created["a"].ID; id != "" {
			ok = append(ok, p)
			if _, err := slow(func() ([]json.RawMessage, error) {
				return jc.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"destroy": []string{id}}, "0"})
			}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		refused = append(refused, p+"="+string(s.NotCreated["a"]))
	}
	t.Logf("PROBE grantable: %s", strings.Join(ok, " "))
	t.Logf("PROBE refused: %s", strings.Join(refused, " | "))
}
