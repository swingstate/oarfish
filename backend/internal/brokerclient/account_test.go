package brokerclient

import (
	"context"
	"strings"
	"testing"
)

const accountTestFP = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// What is sent for the user of the hardware, byte for byte, and what is not.
func TestAccountRequests(t *testing.T) {
	f := newFakeBroker(t, answering(`{"v":1,"code":"already_in_state"}`+"\n"))
	c, ctx := client(f.path), context.Background()
	rev := strings.Repeat("0", 32)
	head := func(op string) string { return `"correlation_id":"` + hostCID + `"` + op }
	for _, x := range []struct {
		q    AccountRequest
		want string
	}{
		{AccountRequest{Action: AccountLinked}, `{` + head(`,"op":"account.linked","v":1}`)},
		{AccountRequest{Action: AccountLink, Name: "anna"}, `{` + head(`,"grant":"`+testGrant+`","name":"anna","op":"account.link","v":1}`)},
		{AccountRequest{Action: AccountKeyAdd, Key: "k", Password: ""}, `{` + head(`,"grant":"`+testGrant+`","key":"k","op":"account.key_add","password":"","v":1}`)},
		{AccountRequest{Action: AccountKeyRemove, Fingerprint: accountTestFP, Revision: rev}, `{` + head(`,"fingerprint":"`+accountTestFP+`","grant":"`+testGrant+`","op":"account.key_remove","revision":"`+rev+`","v":1}`)},
	} {
		if _, code, _ := c.Account(ctx, x.q, testGrant, hostCID); code != "already_in_state" {
			t.Errorf("%s: %s", x.q.Action, code)
		}
		if got := f.lines[len(f.lines)-1]; got != x.want+"\n" {
			t.Errorf("%s\n%s", got, x.want)
		}
	}
	sent := len(f.lines)
	for _, q := range []AccountRequest{{Action: "x"}, {Action: AccountLink, Name: "../x"}, {Action: AccountKeyRemove}, {Action: AccountKeyAdd, Key: strings.Repeat("a", 5000)}} {
		if _, code, _ := c.Account(ctx, q, testGrant, hostCID); code == CodeSuccess {
			t.Errorf("%+v", q)
		}
	}
	if _, code, _ := c.Account(ctx, AccountRequest{Action: AccountUsers}, "", hostCID); code != CodeBadRequest || len(f.lines) != sent {
		t.Error("a request that must not leave was sent")
	}
}

func TestAccountAnswers(t *testing.T) {
	keys := `{"name":"anna","keys":[{"kind":"ssh-ed25519","fingerprint":"` + accountTestFP + `","comment":"laptop"}],"revision":"` + strings.Repeat("0", 32) + `","ssh":{"standard":true,"password":true,"limited":false,"running":true}}`
	for _, x := range []struct {
		action AccountAction
		raw    string
		want   Code
	}{
		{AccountLinked, `{"v":1,"code":"success","account":{}}`, CodeSuccess},
		{AccountUsers, `{"v":1,"code":"success","account":{"users":["anna"]}}`, CodeSuccess},
		{AccountUsers, `{"v":1,"code":"success","account":{"users":["<b>"]}}`, CodeInternal},
		{AccountUnlink, `{"v":1,"code":"success"}`, CodeSuccess},
		{AccountKeys, `{"v":1,"code":"success","account":` + keys + `}`, CodeSuccess},
		{AccountKeys, `{"v":1,"code":"success","account":{"name":"anna"}}`, CodeInternal},
		{AccountLinked, `{"v":1,"code":"success","account":` + keys + `}`, CodeInternal},
		{AccountKeys, `{"v":1,"code":"success"}`, CodeInternal},
		{AccountKeys, `{"v":1,"code":"rate_limited"}`, CodeInternal},
		{AccountKeys, `{"v":1,"code":"rate_limited","retry_after_s":9}`, CodeRateLimited},
		{AccountKeys, `{"v":1,"code":"unheard"}`, CodeInternal},
	} {
		f := newFakeBroker(t, answering(x.raw+"\n"))
		if _, code, _ := client(f.path).Account(context.Background(), AccountRequest{Action: x.action}, testGrant, hostCID); code != x.want {
			t.Errorf("%s: %s", x.raw, code)
		}
	}
}
