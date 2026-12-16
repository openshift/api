package v1

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestOpenStackCSIDriverConfigJSON(t *testing.T) {
	tests := []struct {
		name       string
		attachment CinderAttachmentConfig
		want       string
	}{
		{
			name:       "Nova omits Direct settings",
			attachment: CinderAttachmentConfig{Mode: CinderAttachModeNova},
			want:       `{"mode":"Nova"}`,
		},
		{
			name: "Direct preserves empty settings",
			attachment: CinderAttachmentConfig{
				Mode:   CinderAttachModeDirect,
				Direct: &CinderDirectAttachmentConfig{},
			},
			want: `{"mode":"Direct","direct":{}}`,
		},
		{
			name: "Direct nests backend sources",
			attachment: CinderAttachmentConfig{
				Mode: CinderAttachModeDirect,
				Direct: &CinderDirectAttachmentConfig{
					BackendConfig: []CinderBackendConfig{{
						Name:      "ceph-files",
						Secret:    CinderBackendSecret{Name: "ceph-config"},
						MountPath: CinderBackendMountPathCeph,
					}},
				},
			},
			want: `{"mode":"Direct","direct":{"backendConfig":[{"name":"ceph-files","secret":{"name":"ceph-config"},"mountPath":"/etc/ceph"}]}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := CSIDriverConfigSpec{
				DriverType: OpenStackDriverType,
				OpenStack: OpenStackCSIDriverConfigSpec{
					Type:   OpenStackCinderDriverType,
					Cinder: CinderCSIDriverConfigSpec{Attachment: tt.attachment},
				},
			}
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			wantJSON := `{"driverType":"OpenStack","openstack":{"type":"Cinder","cinder":{"attachment":` + tt.want + `}}}`
			if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("unexpected serialized configuration:\ngot:  %s\nwant: %s", data, wantJSON)
			}
			var roundTrip CSIDriverConfigSpec
			if err := json.Unmarshal(data, &roundTrip); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(config, roundTrip) {
				t.Fatalf("configuration changed during JSON round trip: %#v", roundTrip)
			}
		})
	}
}
