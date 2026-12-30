package git

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Branch is a local branch reference.
type Branch struct {
	Name    string
	Commit  string
	Date    time.Time
	Subject string
}

// Tag is a local tag, annotated or lightweight.
type Tag struct {
	Name       string
	Commit     string // peeled commit, empty if the tag does not point at a commit
	ObjectName string
	Annotated  bool
	TargetType string
	Date       time.Time
	Subject    string
}

// Refs lists local branches and tags in one for-each-ref call.
func (r *Repo) Refs(ctx context.Context) ([]Branch, []Tag, error) {
	out, err := r.run(ctx, "for-each-ref",
		"--format=%(refname)%00%(objectname)%00%(objecttype)%00%(*objectname)%00%(*objecttype)%00%(creatordate:iso-strict)%00%(subject)",
		"refs/heads", "refs/tags")
	if err != nil {
		return nil, nil, err
	}
	var branches []Branch
	var tags []Tag
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) < 6 {
			return nil, nil, fmt.Errorf("unexpected for-each-ref record %q", line)
		}
		refname, objName, objType := f[0], f[1], f[2]
		peeledName, peeledType := "", ""
		if len(f) > 3 {
			peeledName = f[3]
		}
		if len(f) > 4 {
			peeledType = f[4]
		}
		date, _ := time.Parse(time.RFC3339, f[5])
		subject := ""
		if len(f) > 6 {
			subject = f[6]
		}
		switch {
		case strings.HasPrefix(refname, "refs/heads/"):
			if objType != "commit" {
				continue
			}
			branches = append(branches, Branch{Name: strings.TrimPrefix(refname, "refs/heads/"), Commit: objName, Date: date, Subject: subject})
		case strings.HasPrefix(refname, "refs/tags/"):
			t := Tag{Name: strings.TrimPrefix(refname, "refs/tags/"), ObjectName: objName, TargetType: objType, Date: date, Subject: subject}
			switch {
			case objType == "commit":
				t.Commit = objName
			case objType == "tag" && peeledType == "commit":
				t.Annotated = true
				t.Commit = peeledName
			case objType == "tag":
				t.Annotated = true
				t.TargetType = peeledType
			}
			tags = append(tags, t)
		}
	}
	sort.Slice(branches, func(i, j int) bool { return branches[i].Name < branches[j].Name })
	sort.Slice(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })
	return branches, tags, nil
}
