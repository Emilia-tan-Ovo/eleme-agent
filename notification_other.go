//go:build !windows

package main

func readLocalReceipt() (desktopReceipt, string) { return desktopReceipt{}, "unavailable" }
func openLocalReceipts() receiptWriter           { return nil }
