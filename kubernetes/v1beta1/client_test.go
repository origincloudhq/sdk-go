package kubernetesv1beta1_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"go.origincloud.eu/sdk/core"
	kubernetesv1beta1 "go.origincloud.eu/sdk/kubernetes/v1beta1"
)

// Clusters live in a region, and so do the operations their changes answer
// with.
const (
	region  = "projects/p/regions/eu-central1"
	cluster = region + "/clusters/k8s-1"
	pool    = cluster + "/nodePools/workers"
	op      = region + "/operations/op-1"
	subnet  = "//network.origincloudapis.eu/projects/p/zones/eu-central1-az1/subnets/sn-1"
)

// A request as it was sent.
type call struct {
	method, body string
	url          *url.URL
}

// recorder records the requests it is sent and answers each with what
// answer returns for it, or an empty JSON object without one.
type recorder struct {
	answer func(*http.Request) string
	calls  []call
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
	}
	r.calls = append(r.calls, call{req.Method, string(body), req.URL})
	answer := `{}`
	if r.answer != nil {
		answer = r.answer(req)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(answer)),
		Request:    req,
	}, nil
}

func newClient(t *testing.T, rec *recorder, opts ...core.Option) *core.Client {
	t.Helper()
	opts = append(opts, core.WithCredentials(core.AccessToken("t")), core.WithHTTPClient(&http.Client{Transport: rec}))
	client, err := core.NewClient(context.Background(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

var uuid = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// sameJSON compares JSON by value: protojson varies its whitespace on
// purpose.
func sameJSON(got, want string) bool {
	var g, w any
	return json.Unmarshal([]byte(got), &g) == nil && json.Unmarshal([]byte(want), &w) == nil && reflect.DeepEqual(g, w)
}

func TestARegionalClientCallsTheRegionsFrontDoor(t *testing.T) {
	for clientRegion, host := range map[string]string{
		"":            "kubernetes.origincloudapis.eu",
		"eu-central1": "kubernetes.eu-central1.origincloudapis.eu",
	} {
		rec := &recorder{}
		client := newClient(t, rec, core.WithRegion(clientRegion))
		ctx := context.Background()
		if _, err := kubernetesv1beta1.NewClusterClient(client).GetCluster(ctx, &kubernetesv1beta1.GetClusterRequest{Name: cluster}); err != nil {
			t.Fatal(err)
		}
		if _, err := kubernetesv1beta1.NewNodePoolClient(client).GetNodePool(ctx, &kubernetesv1beta1.GetNodePoolRequest{Name: pool}); err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"https://" + host + "/v1beta1/" + cluster, "https://" + host + "/v1beta1/" + pool} {
			if rec.calls[i].url.String() != want {
				t.Errorf("region %q: called %s, want %s", clientRegion, rec.calls[i].url, want)
			}
		}
	}
}

// A full name of the cluster is sent as its relative name; one of another
// service is refused before anything is sent.
func TestAClusterIsNamedOnTheKubernetesHost(t *testing.T) {
	rec := &recorder{}
	clusters := kubernetesv1beta1.NewClusterClient(newClient(t, rec))
	ctx := context.Background()

	if _, err := clusters.GetCluster(ctx, &kubernetesv1beta1.GetClusterRequest{Name: "//kubernetes.origincloudapis.eu/" + cluster}); err != nil {
		t.Fatal(err)
	}
	if got := rec.calls[0].url.Path; got != "/v1beta1/"+cluster {
		t.Errorf("called %s, want /v1beta1/%s", got, cluster)
	}
	_, err := clusters.GetCluster(ctx, &kubernetesv1beta1.GetClusterRequest{Name: "//compute.origincloudapis.eu/" + cluster})
	if !errors.Is(err, core.ErrOtherService) || len(rec.calls) != 1 {
		t.Errorf("another service's name: %v, %d calls", err, len(rec.calls))
	}
	_, err = clusters.GetCluster(ctx, &kubernetesv1beta1.GetClusterRequest{Name: "projects/p/zones/eu-central1-az1/clusters/k8s-1"})
	if err == nil || !strings.Contains(err.Error(), "projects/*/regions/*/clusters/*") || len(rec.calls) != 1 {
		t.Errorf("a zonal name: %v, %d calls", err, len(rec.calls))
	}
}

// Creating a cluster sends the cluster as the body with a request id, and
// waiting on its operation asks the region that holds it.
func TestAClusterIsCreatedAndWaitedFor(t *testing.T) {
	rec := &recorder{answer: func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, ":wait") {
			return `{"name":"` + op + `","done":true,"response":{"@type":"type.googleapis.com/origincloud.kubernetes.v1beta1.Cluster",` +
				`"name":"` + cluster + `","kubernetesVersion":"1.34","state":"RUNNING","endpoint":"https://k8s-1.example","endpointAllowList":["192.0.2.0/24"]}}`
		}
		return `{"name":"` + op + `"}`
	}}
	clusters := kubernetesv1beta1.NewClusterClient(newClient(t, rec, core.WithRegion("eu-central1")))

	created, err := clusters.CreateCluster(context.Background(), &kubernetesv1beta1.CreateClusterRequest{
		Parent:  region,
		Cluster: &kubernetesv1beta1.Cluster{KubernetesVersion: "1.34", EndpointAllowList: []string{"192.0.2.0/24"}, Tags: map[string]string{"env": "prod"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := created.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	sent := rec.calls[0]
	if q := sent.url.Query(); sent.method != "POST" || sent.url.Path != "/v1beta1/"+region+"/clusters" ||
		!sameJSON(sent.body, `{"kubernetesVersion":"1.34","endpointAllowList":["192.0.2.0/24"],"tags":{"env":"prod"}}`) ||
		!uuid.MatchString(q.Get("requestId")) || len(q) != 1 {
		t.Errorf("create: %s %s %s", sent.method, sent.url, sent.body)
	}
	if want := "https://kubernetes.eu-central1.origincloudapis.eu/v1beta1/" + op + ":wait"; rec.calls[1].url.String() != want {
		t.Errorf("waited at %s, want %s", rec.calls[1].url, want)
	}
	if got.GetName() != cluster || got.GetState() != kubernetesv1beta1.Cluster_RUNNING || got.GetEndpointAllowList()[0] != "192.0.2.0/24" {
		t.Errorf("waited for %v", got)
	}
}

// A node pool names its subnet by its full name, which the body carries as
// it is; resizing it is a PATCH with its mask.
func TestEachNodePoolBindingIsSentAsItsHTTPRuleSays(t *testing.T) {
	rec := &recorder{answer: func(*http.Request) string { return `{"name":"` + op + `"}` }}
	pools := kubernetesv1beta1.NewNodePoolClient(newClient(t, rec))
	ctx := context.Background()

	if _, err := pools.CreateNodePool(ctx, &kubernetesv1beta1.CreateNodePoolRequest{
		Parent: cluster, RequestId: "given",
		NodePool: &kubernetesv1beta1.NodePool{Zone: "eu-central1-az1", InstanceType: "m1.large", NodeCount: 3, Subnet: subnet},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.UpdateNodePool(ctx, &kubernetesv1beta1.UpdateNodePoolRequest{
		NodePool:   &kubernetesv1beta1.NodePool{Name: pool, NodeCount: 5},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"node_count"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.ListNodePools(ctx, &kubernetesv1beta1.ListNodePoolsRequest{Parent: cluster, PageSize: 5, PageToken: "next"}); err != nil {
		t.Fatal(err)
	}

	created, updated, listed := rec.calls[0], rec.calls[1], rec.calls[2]
	if q := created.url.Query(); created.method != "POST" || created.url.Path != "/v1beta1/"+cluster+"/nodePools" ||
		!sameJSON(created.body, `{"zone":"eu-central1-az1","instanceType":"m1.large","nodeCount":3,"subnet":"`+subnet+`"}`) ||
		q.Get("requestId") != "given" || len(q) != 1 {
		t.Errorf("create: %s %s %s", created.method, created.url, created.body)
	}
	if q := updated.url.Query(); updated.method != "PATCH" || updated.url.Path != "/v1beta1/"+pool ||
		!sameJSON(updated.body, `{"name":"`+pool+`","nodeCount":5}`) ||
		q.Get("updateMask") != "nodeCount" || !uuid.MatchString(q.Get("requestId")) {
		t.Errorf("update: %s %s %s", updated.method, updated.url, updated.body)
	}
	if q := listed.url.Query(); listed.method != "GET" || listed.url.Path != "/v1beta1/"+cluster+"/nodePools" || listed.body != "" ||
		q.Get("pageSize") != "5" || q.Get("pageToken") != "next" || len(q) != 2 {
		t.Errorf("list: %s %s %s", listed.method, listed.url, listed.body)
	}
}
