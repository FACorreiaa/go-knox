// Package mail holds the email bodies: templ for HTML, plain Go for text.
package mail

import "fmt"

// VerifyEmailText is the plain-text body of the verification email.
func VerifyEmailText(appName, url string) string {
	return fmt.Sprintf("Welcome to %s!\n\nPlease verify your email address by opening this link:\n\n%s\n\nThe link expires in 60 minutes. If you did not create an account, no further action is required.\n", appName, url)
}
