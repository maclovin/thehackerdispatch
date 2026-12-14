package webhooks

type Group struct {
	Name   string
	Events []string
}

// Groups lists every event a webhook can subscribe to. Audited events are sent by audit.Record.
var Groups = []Group{
	{"Stories", []string{"story.published", "story.updated", "story.deleted"}},
	{"Discussion", []string{"comment.created", "comment.deleted"}},
	{"Accounts and sign-in", []string{
		"sign_in.success", "sign_in.failure",
		"user.created", "user.created_by_sso", "user.deleted",
		"user.banned", "user.unbanned",
		"user.role_admin", "user.role_member",
		"user.posting_allowed", "user.posting_revoked",
		"user.password_changed", "user.password_reset",
		"user.mode_sso", "user.mode_local",
		"session.ended", "session.ended_all",
	}},
	{"Admin changes", []string{
		"source.created", "source.updated", "source.enabled", "source.disabled", "source.deleted", "sources.imported",
		"section.created", "section.renamed", "section.channel_set", "section.deleted",
		"prompt.saved",
		"llm.provider_created", "llm.provider_deleted", "llm.model_created", "llm.model_deleted",
		"channel.created", "channel.updated", "channel.deleted",
		"settings.updated",
		"webhook.created", "webhook.updated", "webhook.secret_rotated", "webhook.deleted",
	}},
}

// TestEvent is only sent by the Send test button.
const TestEvent = "webhook.test"

var known = func() map[string]bool {
	m := map[string]bool{}
	for _, g := range Groups {
		for _, e := range g.Events {
			m[e] = true
		}
	}
	return m
}()

func Known(event string) bool { return known[event] }
