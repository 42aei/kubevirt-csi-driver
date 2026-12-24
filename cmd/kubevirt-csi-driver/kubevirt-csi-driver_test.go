package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/container-storage-interface/spec/lib/go/csi"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestResolveNodeID(t *testing.T) {
	tests := []struct {
		name        string
		providerID  string
		annotations map[string]string
		wantNodeID  string
		wantErr     bool
	}{
		{
			name:       "kubevirt providerID with annotation",
			providerID: "kubevirt://my-vm",
			annotations: map[string]string{
				"cluster.x-k8s.io/cluster-namespace": "my-namespace",
			},
			wantNodeID: "my-namespace/my-vm",
			wantErr:    false,
		},
		{
			name:        "kubevirt providerID without annotation",
			providerID:  "kubevirt://my-vm",
			annotations: nil,
			wantNodeID:  "",
			wantErr:     true,
		},
		{
			name:        "kubevirt providerID with empty annotation",
			providerID:  "kubevirt://my-vm",
			annotations: map[string]string{},
			wantNodeID:  "",
			wantErr:     true,
		},
		{
			name:       "empty providerID with annotations",
			providerID: "",
			annotations: map[string]string{
				"csi.kubevirt.io/infra-vm-name":      "annotated-vm",
				"csi.kubevirt.io/infra-vm-namespace": "annotated-namespace",
			},
			wantNodeID: "annotated-namespace/annotated-vm",
			wantErr:    false,
		},
		{
			name:       "non-kubevirt providerID with annotations",
			providerID: "baremetalhost:///openshift-machine-api/worker-0/uuid",
			annotations: map[string]string{
				"csi.kubevirt.io/infra-vm-name":      "annotated-vm",
				"csi.kubevirt.io/infra-vm-namespace": "annotated-namespace",
			},
			wantNodeID: "annotated-namespace/annotated-vm",
			wantErr:    false,
		},
		{
			name:        "non-kubevirt providerID without annotations",
			providerID:  "baremetalhost:///openshift-machine-api/worker-0/uuid",
			annotations: nil,
			wantNodeID:  "",
			wantErr:     true,
		},
		{
			name:        "empty providerID without annotations",
			providerID:  "",
			annotations: nil,
			wantNodeID:  "",
			wantErr:     true,
		},
		{
			name:       "empty providerID with partial annotations (missing namespace)",
			providerID: "",
			annotations: map[string]string{
				"csi.kubevirt.io/infra-vm-name": "annotated-vm",
			},
			wantNodeID: "",
			wantErr:    true,
		},
		{
			name:       "empty providerID with partial annotations (missing name)",
			providerID: "",
			annotations: map[string]string{
				"csi.kubevirt.io/infra-vm-namespace": "annotated-namespace",
			},
			wantNodeID: "",
			wantErr:    true,
		},
		{
			name:       "kubevirt providerID takes precedence over fallback annotations",
			providerID: "kubevirt://provider-vm",
			annotations: map[string]string{
				"cluster.x-k8s.io/cluster-namespace": "provider-namespace",
				"csi.kubevirt.io/infra-vm-name":      "annotated-vm",
				"csi.kubevirt.io/infra-vm-namespace": "annotated-namespace",
			},
			wantNodeID: "provider-namespace/provider-vm",
			wantErr:    false,
		},
		{
			name:       "aws providerID falls back to annotations",
			providerID: "aws:///us-east-1a/i-1234567890abcdef0",
			annotations: map[string]string{
				"csi.kubevirt.io/infra-vm-name":      "annotated-vm",
				"csi.kubevirt.io/infra-vm-namespace": "annotated-namespace",
			},
			wantNodeID: "annotated-namespace/annotated-vm",
			wantErr:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotNodeID, err := resolveNodeID(tt.providerID, tt.annotations)

			if (err != nil) != tt.wantErr {
				t.Errorf("resolveNodeID() error = %v, wantErr %v", err, tt.wantErr)
				return
			}

			if gotNodeID != tt.wantNodeID {
				t.Errorf("resolveNodeID() = %v, want %v", gotNodeID, tt.wantNodeID)
			}

			// Verify error message contains useful information when error is expected
			if tt.wantErr && err != nil {
				errMsg := err.Error()
				if !contains(errMsg, "csi.kubevirt.io/infra-vm-name") {
					t.Errorf("error message should mention the annotation csi.kubevirt.io/infra-vm-name, got: %v", errMsg)
				}
				if !contains(errMsg, "csi.kubevirt.io/infra-vm-namespace") {
					t.Errorf("error message should mention the annotation csi.kubevirt.io/infra-vm-namespace, got: %v", errMsg)
				}
				if !contains(errMsg, "restart") {
					t.Errorf("error message should mention restarting the pod, got: %v", errMsg)
				}
			}
		})
	}
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestNodeServiceZone(t *testing.T) {
	const zoneLabel = "topology.kubernetes.io/zone"

	tests := []struct {
		name         string
		labels       map[string]string
		wantSegments map[string]string
	}{
		{
			name:         "zone label",
			labels:       map[string]string{zoneLabel: "zone-a", "kubernetes.io/hostname": "worker-0"},
			wantSegments: map[string]string{zoneLabel: "zone-a"},
		},
		{name: "no zone label", labels: nil},
		{name: "empty zone label", labels: map[string]string{zoneLabel: ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			driver, err := initializeDriver(&config{
				nodeName:       "worker-0",
				runNodeService: true,
				tenantClientset: fake.NewSimpleClientset(&corev1.Node{
					ObjectMeta: metav1.ObjectMeta{
						Name:        "worker-0",
						Labels:      tt.labels,
						Annotations: map[string]string{"cluster.x-k8s.io/cluster-namespace": "my-namespace"},
					},
					Spec: corev1.NodeSpec{ProviderID: "kubevirt://my-vm"},
				}),
			})

			if tt.wantSegments == nil {
				if err == nil {
					t.Fatal("initializeDriver() should fail for a node without a zone")
				}
				if driver != nil {
					t.Errorf("initializeDriver() returned a driver for a node without a zone")
				}
				for _, want := range []string{"worker-0", zoneLabel} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error should mention %q, got: %v", want, err)
					}
				}
				return
			}

			if err != nil {
				t.Fatalf("initializeDriver() error = %v", err)
			}
			info, err := driver.NodeGetInfo(context.Background(), &csi.NodeGetInfoRequest{})
			if err != nil {
				t.Fatalf("NodeGetInfo() error = %v", err)
			}
			if info.GetNodeId() != "my-namespace/my-vm" {
				t.Errorf("node ID = %q, want %q", info.GetNodeId(), "my-namespace/my-vm")
			}
			if got := info.GetAccessibleTopology().GetSegments(); !reflect.DeepEqual(got, tt.wantSegments) {
				t.Errorf("segments = %v, want %v", got, tt.wantSegments)
			}
		})
	}
}

func TestParseConfigVMIHotplugFallback(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "default", args: nil, want: true},
		{name: "enabled", args: []string{"--enable-vmi-hotplug-fallback=true"}, want: true},
		{name: "disabled", args: []string{"--enable-vmi-hotplug-fallback=false"}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := parseConfig(tt.args)
			if err != nil {
				t.Fatalf("parseConfig() error = %v", err)
			}
			if cfg.enableVMIHotplugFallback != tt.want {
				t.Errorf("enableVMIHotplugFallback = %v, want %v", cfg.enableVMIHotplugFallback, tt.want)
			}
		})
	}
}

func TestParseConfigDVProvisioningCheckTimeout(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want time.Duration
	}{
		{name: "default", args: nil, want: 30 * time.Second},
		{name: "custom 10s", args: []string{"--dv-provisioning-check-timeout=10s"}, want: 10 * time.Second},
		{name: "custom 1m", args: []string{"--dv-provisioning-check-timeout=1m"}, want: time.Minute},
		{name: "zero uses default", args: []string{"--dv-provisioning-check-timeout=0"}, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := parseConfig(tt.args)
			if err != nil {
				t.Fatalf("parseConfig() error = %v", err)
			}
			if cfg.dvProvisioningCheckTimeout != tt.want {
				t.Errorf("dvProvisioningCheckTimeout = %v, want %v", cfg.dvProvisioningCheckTimeout, tt.want)
			}
		})
	}
}
