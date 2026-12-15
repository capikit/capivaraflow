package domain

import "testing"

// A server folder and the server's network reach capivaraflow itself: only the
// system workspace may use them.
func TestHostAccessIsForTheSystemWorkspace(t *testing.T) {
	for _, ws := range []string{"w1", SystemWorkspaceID} {
		wantOK := ws == SystemWorkspaceID
		svc := Service{WorkspaceID: ws, Name: "web", Image: "nginx", Volumes: []ServiceVolume{{Source: "/srv/data", Target: "/data"}}}
		if err := svc.Normalize(); (err == nil) != wantOK {
			t.Errorf("%s: application with a server folder: %v", ws, err)
		}
		svc = Service{WorkspaceID: ws, Name: "web", Image: "nginx", Network: "host"}
		if err := svc.Normalize(); (err == nil) != wantOK {
			t.Errorf("%s: application on the server's network: %v", ws, err)
		}
		job := Job{WorkspaceID: ws, Name: "j", Image: "alpine", Network: "host", Volumes: []ServiceVolume{{Source: "/srv", Target: "/x"}}}
		if err := job.Normalize(); (err == nil) != wantOK {
			t.Errorf("%s: job: %v", ws, err)
		}
	}
	svc := Service{WorkspaceID: "w1", Name: "web", Image: "nginx", Volumes: []ServiceVolume{{Source: "data", Target: "/data"}}}
	if err := svc.Normalize(); err != nil {
		t.Errorf("a named volume: %v", err)
	}
}
