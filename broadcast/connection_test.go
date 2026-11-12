package broadcast

import (
	"encoding/json/v2"
	"net/url"
	"testing"
)

// The credentials and values of the Pusher HTTP API's documented examples.
var documented = &Reverb{AppID: "3", Key: "278d425bdf160c739803", Secret: "7ad3773142a6692b25b8", URL: "http://localhost:8080"}

func TestRequestsAreSignedAsThePusherAPIDocumentsThem(t *testing.T) {
	body, err := json.Marshal(event{Name: "foo", Channels: []string{"project-3"}, Data: `{"some":"data"}`})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"foo","channels":["project-3"],"data":"{\"some\":\"data\"}"}`; string(body) != want {
		t.Fatalf("the body is %s, want %s", body, want)
	}

	query, err := url.ParseQuery(documented.signedQuery("/apps/3/events", body, 1353088179))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := query.Get("body_md5"), "ec365a775a4cd0599faeb73354201b6f"; got != want {
		t.Errorf("body_md5 is %s, want %s", got, want)
	}
	if got, want := query.Get("auth_signature"), "da454824c97ba181a32ccc17a72625ba02771f50b50e1e7430e47a1f3f457e6c"; got != want {
		t.Errorf("auth_signature is %s, want %s", got, want)
	}
}

func TestGrantsAreSignedAsThePusherAPIDocumentsThem(t *testing.T) {
	private, err := documented.grant("1234.1234", "private-foobar", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Grant{Auth: "278d425bdf160c739803:58df8b0c36d6982b82c3ecf6b4662e34fe8c25bba48f5369f135bf843651c3a4"}); private != want {
		t.Errorf("the private grant is %+v, want %+v", private, want)
	}

	data := `{"user_id":10,"user_info":{"name":"Mr. Channel"}}`
	presence, err := documented.grant("1234.1234", "presence-foobar", data)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Grant{Auth: "278d425bdf160c739803:fc92c2263fd5b72721e20dd1a06a900e6b3c4fbfac6cb9b098d68eb7911498a2", ChannelData: data}); presence != want {
		t.Errorf("the presence grant is %+v, want %+v", presence, want)
	}
}
