package shop

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestRefStringParseAndJSON(t *testing.T) {
	ref := Ref{Shop: "digikala", ID: "123"}
	if ref.String() != "digikala:123" {
		t.Fatal(ref.String())
	}
	got, err := ParseRef("technolife:43395")
	if err != nil || got != (Ref{"technolife", "43395"}) {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range []string{"", "digikala", "digikala:", ":1", "Digikala:1", "a:1", "digikala:1 2"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	raw, _ := json.Marshal(struct{ R Ref }{ref})
	if string(raw) != `{"R":"digikala:123"}` {
		t.Fatal(string(raw))
	}
	var back struct{ R Ref }
	if err := json.Unmarshal(raw, &back); err != nil || back.R != ref {
		t.Fatalf("%v %v", back, err)
	}
	if json.Unmarshal([]byte(`{"R":"nope"}`), &back) == nil {
		t.Fatal("bad ref accepted")
	}
}

type stub struct {
	code  string
	found []Listing
	err   error
	wait  time.Duration
}

func (s stub) Code() string         { return s.code }
func (s stub) ImageHosts() []string { return nil }
func (s stub) Search(ctx context.Context, _ string) ([]Listing, error) {
	if s.wait > 0 {
		select {
		case <-time.After(s.wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.found, s.err
}
func (s stub) Listing(_ context.Context, id string) (Listing, error) {
	return Listing{Title: s.code + id}, s.err
}
func (s stub) Specs(_ context.Context, id string) (ProductSpecs, error) {
	return ProductSpecs{Title: s.code + id}, s.err
}

func TestRegistrySearchFansOutAndReportsFailures(t *testing.T) {
	a := Listing{Ref: Ref{"aa", "1"}}
	b := Listing{Ref: Ref{"bb", "2"}}
	r, err := NewRegistry(stub{code: "bb", found: []Listing{b}}, stub{code: "aa", found: []Listing{a}},
		stub{code: "cc", err: ErrUnavailable}, stub{code: "dd", wait: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	r.timeout = 20 * time.Millisecond
	found, failed := r.Search(context.Background(), "q")
	if !reflect.DeepEqual(found, []Listing{a, b}) || !reflect.DeepEqual(failed, []string{"cc", "dd"}) {
		t.Fatalf("found %v failed %v", found, failed)
	}
	if l, err := r.Listing(context.Background(), Ref{"bb", "9"}); err != nil || l.Title != "bb9" || l.Ref != (Ref{"bb", "9"}) {
		t.Fatalf("%+v %v", l, err)
	}
	if sp, err := r.Specs(context.Background(), Ref{"aa", "3"}); err != nil || sp.Title != "aa3" {
		t.Fatalf("%+v %v", sp, err)
	}
	if _, err := r.Listing(context.Background(), Ref{"zz", "1"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown shop: %v", err)
	}
	if _, err := NewRegistry(stub{code: "aa"}, stub{code: "aa"}); err == nil {
		t.Fatal("duplicate shop accepted")
	}
}

func TestPageOfCutsSitePagesInTwo(t *testing.T) {
	listings := func(n int) []Listing { return make([]Listing, n) }
	for _, tc := range []struct {
		site, page, want int
		more             bool
	}{
		{20, 1, PageSize, true}, {20, 2, 20 - PageSize, true}, {20, 3, PageSize, true},
		{PageSize, 1, PageSize, false}, {PageSize, 2, 0, false}, {5, 3, 5, false}, {0, 1, 0, false},
	} {
		got, more := PageOf(listings(tc.site), tc.page)
		if len(got) != tc.want || more != tc.more {
			t.Errorf("PageOf(%d, page %d) = %d, %v; want %d, %v", tc.site, tc.page, len(got), more, tc.want, tc.more)
		}
	}
	for page, want := range map[int]int{1: 1, 2: 1, 3: 2, 4: 2, 5: 3} {
		if got := SitePage(page); got != want {
			t.Errorf("SitePage(%d) = %d, want %d", page, got, want)
		}
	}
}

type pagedStub struct {
	stub
	pages [][]Listing
}

func (s pagedStub) SearchPage(_ context.Context, _ string, page int) ([]Listing, bool, error) {
	if page > len(s.pages) {
		return nil, false, nil
	}
	return s.pages[page-1], page < len(s.pages), nil
}

func TestRegistrySearchPage(t *testing.T) {
	a1, a2, b := Listing{Ref: Ref{"aa", "1"}}, Listing{Ref: Ref{"aa", "2"}}, Listing{Ref: Ref{"bb", "1"}}
	r, err := NewRegistry(pagedStub{stub{code: "aa"}, [][]Listing{{a1}, {a2}}}, stub{code: "bb", found: []Listing{b}})
	if err != nil {
		t.Fatal(err)
	}
	found, failed, more := r.SearchPage(context.Background(), "q", 1)
	if !reflect.DeepEqual(found, []Listing{a1, b}) || len(failed) != 0 || !more {
		t.Fatalf("page 1: %v %v %v", found, failed, more)
	}
	// A shop that cannot page is not asked again.
	found, failed, more = r.SearchPage(context.Background(), "q", 2)
	if !reflect.DeepEqual(found, []Listing{a2}) || len(failed) != 0 || more {
		t.Fatalf("page 2: %v %v %v", found, failed, more)
	}
}
