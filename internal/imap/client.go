package imap

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/zachatrocity/voyage/internal/config"
)

const (
	defaultDialTimeout = 30 * time.Second
	defaultFetchBatch  = 25
)

var _ MailSource = (*Client)(nil)

// Client is a pure-Go read-only IMAP MailSource backed by go-imap/v2.
type Client struct {
	DialTimeout time.Duration
	BatchSize   int
}

// NewClient creates a new IMAP Client with default timeouts and batching.
func NewClient() *Client {
	return &Client{
		DialTimeout: defaultDialTimeout,
		BatchSize:   defaultFetchBatch,
	}
}

// FetchNew connects to the account's IMAP server in read-only mode (EXAMINE + BODY.PEEK[]),
// discovers new UIDs since lastUID (or within LookbackDays on initial sync), and fetches
// their raw RFC822 payloads in batches.
func (c *Client) FetchNew(ctx context.Context, acct config.IMAPAccount, folder string, uidValidity uint32, lastUID uint32) (*FetchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	port := acct.Port
	if port <= 0 {
		port = config.DefaultIMAPPort
	}
	addr := net.JoinHostPort(acct.Host, strconv.Itoa(port))

	dialTimeout := c.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, ctx.Err()
		}
		if remaining < dialTimeout {
			dialTimeout = remaining
		}
	}

	dialer := &net.Dialer{Timeout: dialTimeout}
	opts := &imapclient.Options{
		TLSConfig: &tls.Config{
			ServerName: acct.Host,
			MinVersion: tls.VersionTLS12,
		},
		Dialer: dialer,
	}

	var (
		ic  *imapclient.Client
		err error
	)
	if acct.TLS {
		ic, err = imapclient.DialTLS(addr, opts)
	} else {
		ic, err = imapclient.DialInsecure(addr, opts)
	}
	if err != nil {
		return nil, fmt.Errorf("imap dial %s: %w", addr, err)
	}

	// Ensure cancellation aborts any blocked socket read/write cleanly.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = ic.Close()
		case <-done:
		}
	}()

	defer func() {
		_ = ic.Logout().Wait()
		_ = ic.Close()
	}()

	if err := ic.Login(acct.Username, acct.Password).Wait(); err != nil {
		return nil, fmt.Errorf("imap login %s (%s): %w", acct.ID, acct.Host, err)
	}

	selectedFolder := folder
	selectOpts := &goimap.SelectOptions{ReadOnly: true}
	selected, err := ic.Select(selectedFolder, selectOpts).Wait()
	if err != nil && strings.EqualFold(selectedFolder, "[Gmail]/All Mail") {
		log.Printf("imap: account=%s failed to select %q (%v); falling back to INBOX", acct.ID, selectedFolder, err)
		selectedFolder = "INBOX"
		selected, err = ic.Select(selectedFolder, selectOpts).Wait()
	}
	if err != nil {
		return nil, fmt.Errorf("imap select %q: %w", selectedFolder, err)
	}

	effectiveLastUID := lastUID
	if uidValidity != 0 && selected.UIDValidity != uidValidity {
		effectiveLastUID = 0
	}

	criteria := buildSearchCriteria(effectiveLastUID, acct.LookbackDays, time.Now().UTC())
	searchData, err := ic.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("imap uid search %q: %w", selectedFolder, err)
	}

	uids := selectUIDsToFetch(searchData.AllUIDs(), effectiveLastUID, acct.MaxMessages)
	result := &FetchResult{
		Folder:      selectedFolder,
		UIDValidity: selected.UIDValidity,
		LastUID:     effectiveLastUID,
	}
	if len(uids) == 0 {
		return result, nil
	}

	batchSize := c.BatchSize
	if batchSize <= 0 {
		batchSize = defaultFetchBatch
	}

	bodySection := &goimap.FetchItemBodySection{Peek: true}
	fetchOpts := &goimap.FetchOptions{
		UID:          true,
		Flags:        true,
		InternalDate: true,
		BodySection:  []*goimap.FetchItemBodySection{bodySection},
	}

	maxUID := effectiveLastUID
	result.Messages = make([]FetchedMessage, 0, len(uids))

	for start := 0; start < len(uids); start += batchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := start + batchSize
		if end > len(uids) {
			end = len(uids)
		}
		batch := uids[start:end]

		uidSet := goimap.UIDSetNum(batch...)
		buffers, err := ic.Fetch(uidSet, fetchOpts).Collect()
		if err != nil {
			return nil, fmt.Errorf("imap fetch %q batch [%d:%d]: %w", selectedFolder, start, end, err)
		}

		for _, buf := range buffers {
			msgUID := uint32(buf.UID)
			if msgUID == 0 || msgUID <= effectiveLastUID {
				continue
			}

			raw := buf.FindBodySection(bodySection)
			if len(raw) == 0 && len(buf.BodySection) > 0 {
				raw = buf.BodySection[0].Bytes
			}

			flags := make([]string, 0, len(buf.Flags))
			for _, f := range buf.Flags {
				flags = append(flags, string(f))
			}

			result.Messages = append(result.Messages, FetchedMessage{
				AccountID:    acct.ID,
				Folder:       selectedFolder,
				UID:          msgUID,
				InternalDate: buf.InternalDate.UTC(),
				Flags:        flags,
				Raw:          raw,
			})
			if msgUID > maxUID {
				maxUID = msgUID
			}
		}

		if batchMax := uint32(batch[len(batch)-1]); batchMax > maxUID {
			maxUID = batchMax
		}
	}

	slices.SortFunc(result.Messages, func(a, b FetchedMessage) int {
		switch {
		case a.UID < b.UID:
			return -1
		case a.UID > b.UID:
			return 1
		default:
			return 0
		}
	})
	result.LastUID = maxUID

	return result, nil
}

func buildSearchCriteria(lastUID uint32, lookbackDays int, now time.Time) *goimap.SearchCriteria {
	criteria := &goimap.SearchCriteria{}
	if lastUID > 0 {
		criteria.UID = []goimap.UIDSet{
			{
				goimap.UIDRange{
					Start: goimap.UID(lastUID + 1),
					Stop:  0,
				},
			},
		}
	} else if lookbackDays > 0 {
		criteria.Since = now.AddDate(0, 0, -lookbackDays)
	}
	return criteria
}

func selectUIDsToFetch(rawUIDs []goimap.UID, lastUID uint32, maxMessages int) []goimap.UID {
	filtered := make([]goimap.UID, 0, len(rawUIDs))
	for _, uid := range rawUIDs {
		if uint32(uid) > lastUID {
			filtered = append(filtered, uid)
		}
	}
	slices.Sort(filtered)
	if maxMessages > 0 && len(filtered) > maxMessages {
		filtered = filtered[len(filtered)-maxMessages:]
	}
	return filtered
}
