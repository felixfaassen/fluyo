//go:build contract

package contract

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
	var ok, refused []string
	for _, p := range []string{"authenticate", "authenticateWithAlias", "calendarAlarmsSend", "calendarBookingManageTemplates", "calendarBookingPublish", "calendarPollInvite", "calendarPollPublicLink", "calendarSchedulingReceive", "calendarSchedulingSend", "davCalAcl", "davCalCopy", "davCalDelete", "davCalFreeBusyQuery", "davCalGet", "davCalLock", "davCalMkCol", "davCalMove", "davCalMultiGet", "davCalPropFind", "davCalPropPatch", "davCalPut", "davCalQuery", "davCardAcl", "davCardCopy", "davCardDelete", "davCardGet", "davCardLock", "davCardMkCol", "davCardMove", "davCardMultiGet", "davCardPropFind", "davCardPropPatch", "davCardPut", "davCardQuery", "davExpandProperty", "davPrincipalAcl", "davPrincipalList", "davPrincipalMatch", "davPrincipalSearch", "davPrincipalSearchPropSet", "davSyncCollection", "emailReceive", "emailSend", "imapAclGet", "imapAclSet", "imapAppend", "imapAuthenticate", "imapCapability", "imapCopy", "imapCreate", "imapDelete", "imapEnable", "imapExamine", "imapExpunge", "imapFetch", "imapId", "imapIdle", "imapList", "imapListRights", "imapLsub", "imapMetadataGet", "imapMetadataPrivate", "imapMetadataSet", "imapMove", "imapMyRights", "imapNamespace", "imapRename", "imapSearch", "imapSelect", "imapSort", "imapStatus", "imapStore", "imapSubscribe", "imapThread", "jmapAddressBookChanges", "jmapAddressBookCreate", "jmapAddressBookDestroy", "jmapAddressBookGet", "jmapAddressBookUpdate", "jmapBlobCopy", "jmapBlobGet", "jmapBlobLookup", "jmapBlobUpload", "jmapCalendarChanges", "jmapCalendarCreate", "jmapCalendarDestroy", "jmapCalendarEventChanges", "jmapCalendarEventCopy", "jmapCalendarEventCreate", "jmapCalendarEventDestroy", "jmapCalendarEventGet", "jmapCalendarEventNotificationChanges", "jmapCalendarEventNotificationCreate", "jmapCalendarEventNotificationDestroy", "jmapCalendarEventNotificationGet", "jmapCalendarEventNotificationQuery", "jmapCalendarEventNotificationQueryChanges", "jmapCalendarEventNotificationUpdate", "jmapCalendarEventParse", "jmapCalendarEventQuery", "jmapCalendarEventQueryChanges", "jmapCalendarEventUpdate", "jmapCalendarGet", "jmapCalendarUpdate", "jmapContactCardChanges", "jmapContactCardCopy", "jmapContactCardCreate", "jmapContactCardDestroy", "jmapContactCardGet", "jmapContactCardParse", "jmapContactCardQuery", "jmapContactCardQueryChanges", "jmapContactCardUpdate", "jmapCoreEcho", "jmapEmailChanges", "jmapEmailCopy", "jmapEmailCreate", "jmapEmailDestroy", "jmapEmailGet", "jmapEmailImport", "jmapEmailParse", "jmapEmailQuery", "jmapEmailQueryChanges", "jmapEmailSubmissionChanges", "jmapEmailSubmissionCreate", "jmapEmailSubmissionDestroy", "jmapEmailSubmissionGet", "jmapEmailSubmissionQuery", "jmapEmailSubmissionQueryChanges", "jmapEmailSubmissionUpdate", "jmapEmailUpdate", "jmapIdentityChanges", "jmapIdentityCreate", "jmapIdentityDestroy", "jmapIdentityGet", "jmapIdentityUpdate", "jmapMailboxChanges", "jmapMailboxCreate", "jmapMailboxDestroy", "jmapMailboxGet", "jmapMailboxQuery", "jmapMailboxQueryChanges", "jmapMailboxUpdate", "jmapMetadataGet", "jmapMetadataPrivate", "jmapMetadataSet", "jmapParticipantIdentityChanges", "jmapParticipantIdentityCreate", "jmapParticipantIdentityDestroy", "jmapParticipantIdentityGet", "jmapParticipantIdentityUpdate", "jmapPrincipalChanges", "jmapPrincipalGet", "jmapPrincipalGetAvailability", "jmapPrincipalQuery", "jmapPrincipalQueryChanges", "jmapPushSubscriptionCreate", "jmapPushSubscriptionDestroy", "jmapPushSubscriptionGet", "jmapPushSubscriptionUpdate", "jmapQuotaChanges", "jmapQuotaGet", "jmapQuotaQuery", "jmapQuotaQueryChanges", "jmapSearchSnippetGet", "jmapShareNotificationChanges", "jmapShareNotificationCreate", "jmapShareNotificationDestroy", "jmapShareNotificationGet", "jmapShareNotificationQuery", "jmapShareNotificationQueryChanges", "jmapShareNotificationUpdate", "jmapSieveScriptCreate", "jmapSieveScriptDestroy", "jmapSieveScriptGet", "jmapSieveScriptQuery", "jmapSieveScriptUpdate", "jmapSieveScriptValidate", "jmapThreadChanges", "jmapThreadGet", "jmapVacationResponseCreate", "jmapVacationResponseDestroy", "jmapVacationResponseGet", "jmapVacationResponseUpdate", "pop3Authenticate", "pop3Dele", "pop3List", "pop3Retr", "pop3Stat", "pop3Uidl", "sieveAuthenticate", "sieveCheckScript", "sieveDeleteScript", "sieveGetScript", "sieveHaveSpace", "sieveListScripts", "sievePutScript", "sieveRenameScript", "sieveSetActive"} {
		res, err := jc.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"create": map[string]any{"a": map[string]any{
			"description": "probe " + p, "permissions": map[string]any{"@type": "Replace", "permissions": map[string]bool{"authenticate": true, p: true}}}}}, "0"})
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
			if _, err := jc.Call(ctx, jmap.Invocation{"x:AppPassword/set", map[string]any{"destroy": []string{id}}, "0"}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		refused = append(refused, p+"="+string(s.NotCreated["a"]))
	}
	t.Logf("PROBE grantable: %s", strings.Join(ok, " "))
	t.Logf("PROBE refused: %s", strings.Join(refused, " | "))
}
