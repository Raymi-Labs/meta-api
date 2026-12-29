package common

import "testing"

func TestNormalizeEmailAddressLowercasesDomainOnly(t *testing.T) {
	got := NormalizeEmailAddress("  User.Name+Tag@Gmail.COM  ")
	want := "User.Name+Tag@gmail.com"
	if got != want {
		t.Fatalf("NormalizeEmailAddress() = %q, want %q", got, want)
	}
}

func TestEmailDomainInWhitelistIgnoresCaseAndSpace(t *testing.T) {
	if !EmailDomainInWhitelist(" Gmail.COM ", []string{"qq.com", " gmail.com "}) {
		t.Fatal("expected mixed-case domain to match normalized whitelist")
	}
	if EmailDomainInWhitelist("example.com", []string{"qq.com", "gmail.com"}) {
		t.Fatal("expected unrelated domain to be rejected")
	}
}

func TestValidateEmailAddress(t *testing.T) {
	tests := []struct {
		name  string
		email string
		valid bool
	}{
		{name: "normal", email: "User.Name+Tag@Gmail.COM", valid: true},
		{name: "dotted gmail", email: "first.last@gmail.com", valid: true},
		{name: "multi dot gmail", email: "a.b.c@gmail.com", valid: true},
		{name: "trimmed", email: "  user@example.com  ", valid: true},
		{name: "leading dot local", email: ".user@gmail.com", valid: false},
		{name: "trailing dot local", email: "user.@gmail.com", valid: false},
		{name: "consecutive dots local", email: "user..name@gmail.com", valid: false},
		{name: "comma in domain", email: "2370708759@qq,com", valid: false},
		{name: "multiple at signs", email: "user@@example.com", valid: false},
		{name: "display name", email: "User <user@example.com>", valid: false},
		{name: "embedded whitespace", email: "user @example.com", valid: false},
		{name: "newline injection", email: "user@example.com\nBcc:evil@example.com", valid: false},
		{name: "missing local part", email: "@example.com", valid: false},
		{name: "missing domain", email: "user@", valid: false},
		{name: "consecutive domain dots", email: "user@example..com", valid: false},
		{name: "invalid domain label", email: "user@-example.com", valid: false},
		{name: "underscore in domain", email: "user@exam_ple.com", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateEmailAddress(tt.email)
			if (err == nil) != tt.valid {
				t.Fatalf("ValidateEmailAddress(%q) error = %v, valid = %v", tt.email, err, tt.valid)
			}
		})
	}
}

func TestIsGmailDomain(t *testing.T) {
	tests := []struct {
		domain string
		want   bool
	}{
		{domain: "gmail.com", want: true},
		{domain: " Gmail.COM ", want: true},
		{domain: "googlemail.com", want: true},
		{domain: "GOOGLEMAIL.COM", want: true},
		{domain: "g.mail.com", want: false},
		{domain: "mygmail.com", want: false},
		{domain: "outlook.com", want: false},
		{domain: "", want: false},
	}
	for _, tt := range tests {
		if got := IsGmailDomain(tt.domain); got != tt.want {
			t.Fatalf("IsGmailDomain(%q) = %v, want %v", tt.domain, got, tt.want)
		}
	}
}

func TestEmailHasPlusAlias(t *testing.T) {
	tests := []struct {
		email string
		want  bool
	}{
		{email: "user+tag@gmail.com", want: true},
		{email: "user.name+1@outlook.com", want: true},
		{email: "first.last@gmail.com", want: false},
		{email: "plain@qq.com", want: false},
		{email: "invalid-without-at+sign", want: false},
	}
	for _, tt := range tests {
		if got := EmailHasPlusAlias(tt.email); got != tt.want {
			t.Fatalf("EmailHasPlusAlias(%q) = %v, want %v", tt.email, got, tt.want)
		}
	}
}

func TestCanonicalizeEmail(t *testing.T) {
	tests := []struct {
		name  string
		email string
		want  string
	}{
		{name: "gmail strips dots and lowercases", email: "  First.Last@Gmail.COM  ", want: "firstlast@gmail.com"},
		{name: "gmail strips multiple dots and plus suffix", email: "A.B.C+promo@gmail.com", want: "abc@gmail.com"},
		{name: "googlemail aliases to gmail", email: "First.Last+tag@GoogleMail.com", want: "firstlast@gmail.com"},
		{name: "non-gmail preserves dots", email: "First.Last@Outlook.COM", want: "first.last@outlook.com"},
		{name: "lookalike domain preserves dots", email: "First.Last@g.mail.com", want: "first.last@g.mail.com"},
		{name: "malformed dots-only gmail does not collapse to empty local", email: "...@gmail.com", want: "...@gmail.com"},
		{name: "malformed plus-only gmail does not collapse to empty local", email: "+tag@gmail.com", want: "+tag@gmail.com"},
		{name: "empty string", email: "   ", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanonicalizeEmail(tt.email); got != tt.want {
				t.Fatalf("CanonicalizeEmail(%q) = %q, want %q", tt.email, got, tt.want)
			}
		})
	}
}
