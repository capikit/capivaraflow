package orchestrator

// The image of a version. A name such as app:latest stands for another image
// after every build, so a version keeps the one its first copy started from:
// the copies that come later (more of them, one in the place of another) are
// the same program, and going back to a version is going back to its program,
// not only to its settings. A new version, a restart included, looks the name
// up again.

import (
	"context"
	"slices"
	"strings"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
)

// revisionImage is the image of a revision, read once for each.
type revisionImage struct {
	revision int
	id       string // empty: none of its copies started so far
}

// imageOf is the id of the image the copies of st's current revision run;
// empty when none started so far. running are its copies.
func (o *Orchestrator) imageOf(ctx context.Context, st *state, running []container.Info) string {
	rs, ok := o.store.(RevisionStore)
	if !ok || st.svc.Revision == 0 {
		return ""
	}
	if st.image.revision != st.svc.Revision {
		rev, err := rs.ServiceRevision(ctx, st.svc.ID, st.svc.Revision)
		if err != nil {
			return "" // the next pass asks again
		}
		st.image = revisionImage{revision: rev.Number, id: rev.ImageID}
	}
	if st.image.id == "" {
		// A version of before images were kept: its copies know.
		for _, c := range running {
			id := c.ImageID
			if id == "" { // not every engine says it in its list
				full, err := o.eng.Inspect(ctx, c.ID)
				if err != nil {
					continue
				}
				id = full.ImageID
			}
			if id != "" {
				o.keepImage(ctx, st, id)
				break
			}
		}
	}
	return st.image.id
}

// keepImage records that the copies of st's current revision run the image id.
func (o *Orchestrator) keepImage(ctx context.Context, st *state, id string) {
	rs, ok := o.store.(RevisionStore)
	if !ok || st.svc.Revision == 0 || id == "" {
		return
	}
	st.image = revisionImage{revision: st.svc.Revision, id: id}
	if err := rs.SetRevisionImage(ctx, st.svc.ID, st.svc.Revision, id); err != nil {
		o.log.Warn("orchestrator: image of the revision", "service", st.svc.Name, "error", err)
	}
}

// hasImage tells whether the image with this id is here, for the workspace
// to use.
func (o *Orchestrator) hasImage(ctx context.Context, workspaceID, id string) bool {
	if id == "" || !container.ImageAllowed(o.eng, id, workspaceID) {
		return false
	}
	list, err := o.eng.Images(ctx)
	return err == nil && slices.ContainsFunc(list, func(i container.ImageInfo) bool { return bareID(i.ID) == bareID(id) })
}

// bareID is an image's id without the name of its hash, which not every
// engine writes.
func bareID(id string) string { return strings.TrimPrefix(id, "sha256:") }

// noteImageGone tells that a version's copies start from another image than
// the ones before.
func (o *Orchestrator) noteImageGone(st *state) {
	o.events.Warning(o.obj(st), domain.ReasonFailed, "The image version %d ran is no longer on the server: its copies start from what %s is now",
		st.svc.Revision, st.svc.Image)
}
