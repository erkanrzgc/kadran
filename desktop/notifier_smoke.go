//go:build windows && smoke

package main

import "fmt"

// Duman testi gerçek bildirim göstermez; gösterilecek olanı günlüğe yazar.
type loggedNotifier struct{}

func newNotifier(func()) notifier { return loggedNotifier{} }

func (loggedNotifier) Show(title, body string) error {
	fmt.Printf("notification: %q %q\n", title, body)
	return nil
}

func (loggedNotifier) Close() {}
