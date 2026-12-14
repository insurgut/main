package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

const profileCatalogAgent = "yechat-profile/1.0 (https://ye-chat.ru/)"

type portraitLicense struct {
	Title      string `json:"title"`
	Author     string `json:"author,omitempty"`
	License    string `json:"license"`
	LicenseURL string `json:"license_url"`
	Source     string `json:"source"`
	Credit     string `json:"credit,omitempty"`
}
type appearanceOptions struct {
	PortraitDetails *portraitLicense `json:"portrait_details,omitempty"`
	Palettes        [][]string       `json:"palettes,omitempty"`
	Custom          bool             `json:"custom,omitempty"`
	Portrait        bool             `json:"portrait,omitempty"`
	PortraitURL     string           `json:"-"`
}

type catalogEntity struct {
	Labels  map[string]struct{ Value string }
	Aliases map[string][]struct{ Value string }
	Claims  map[string][]struct {
		Rank     string
		Mainsnak struct {
			Datavalue struct{ Value json.RawMessage }
		}
	}
}

func (entity catalogEntity) values(property string) []json.RawMessage {
	var values []json.RawMessage
	for _, claim := range entity.Claims[property] {
		if claim.Rank != "deprecated" && len(claim.Mainsnak.Datavalue.Value) != 0 {
			values = append(values, claim.Mainsnak.Datavalue.Value)
		}
	}
	return values
}

func (entity catalogEntity) has(property string, ids ...string) bool {
	for _, raw := range entity.values(property) {
		var value struct{ ID string }
		if json.Unmarshal(raw, &value) == nil {
			for _, id := range ids {
				if id == value.ID {
					return true
				}
			}
		}
	}
	return false
}

func catalogKey(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		if r == ' ' || r == '_' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

func (entity catalogEntity) exact(key string) bool {
	for _, label := range entity.Labels {
		if catalogKey(label.Value) == key {
			return true
		}
	}
	for _, aliases := range entity.Aliases {
		for _, label := range aliases {
			if catalogKey(label.Value) == key {
				return true
			}
		}
	}
	return false
}

var catalogID = regexp.MustCompile(`^Q[1-9][0-9]{0,12}$`)
var huePattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

var profileCatalogHTTP = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func catalogRequest(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", profileCatalogAgent)
	response, err := profileCatalogHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, errors.New("catalog unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("catalog response too large")
	}
	return data, err
}

var placeTonesByCountry = map[string][]string{
	"CA": {"#D91D36", "#F9FAFF", "#A90025"}, "US": {"#D12247", "#F6F5FA", "#294792"},
	"GB": {"#263E88", "#F6F7FF", "#D32049"}, "FR": {"#2947A1", "#F8F7FF", "#E02E53"},
	"DE": {"#383239", "#DC3548", "#FFCD48"}, "RU": {"#F7F9FF", "#3263CB", "#E33456"},
	"UA": {"#2868CD", "#FFCF36", "#164DB5"}, "JP": {"#F7F6F9", "#D82D56", "#A8143B"},
	"CN": {"#C72B3D", "#FFDA55", "#A11D30"}, "IN": {"#F88942", "#F9F7F0", "#279050"},
	"BR": {"#128655", "#F0CF41", "#28469D"}, "MX": {"#158966", "#F6F7EF", "#D2384C"},
	"IT": {"#169965", "#F9FCF5", "#D13656"}, "ES": {"#CE2741", "#F1CC43", "#A71E39"},
	"PT": {"#1E8954", "#CA2E46", "#FFD847"}, "AU": {"#284590", "#F1F4FF", "#D82C52"},
	"KR": {"#F9F9FD", "#D44159", "#2861AC"}, "TR": {"#CD2542", "#FBF5F7", "#AE213D"},
	"KZ": {"#31A9C9", "#FBCB32", "#167499"}, "PL": {"#F9F8FF", "#DD2E55", "#B9204B"},
	"NL": {"#CA3347", "#FAFAFF", "#2A5594"}, "CH": {"#CB2346", "#F8F6FB", "#9A1933"},
	"SE": {"#2361A0", "#F8C83A", "#1D528F"}, "NO": {"#D63557", "#F8F6FC", "#2D437B"},
	"FI": {"#F1F6FB", "#2B5696", "#4473BE"}, "DK": {"#C22D54", "#FCF8F9", "#AD234C"},
	"AT": {"#DB3456", "#FCF9FC", "#BA2348"}, "IL": {"#F8FAFD", "#3571BC", "#1649AE"},
}

func catalogPalettes(colors []string) [][]string {
	a, b, c := colors[0], colors[1], colors[2]
	return [][]string{{a, b, c}, {c, b, a}, {a, c}, {b, a}, {c, b}}
}

func canonicalPortraitURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || (parsed.Host != "upload.wikimedia.org" && parsed.Host != "thumb.wikimedia.org") ||
		parsed.User != nil || !strings.HasPrefix(parsed.Path, "/wikipedia/commons/thumb/") || parsed.Fragment != "" {
		return ""
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return ""
	}
	for key := range query {
		if key != "utm_source" && key != "utm_campaign" && key != "utm_content" {
			return ""
		}
	}
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	return parsed.String()
}
func safePortraitURL(raw string) bool { return raw != "" && raw == canonicalPortraitURL(raw) }

var creditTags = regexp.MustCompile(`<[^>]*>`)
var approvedPortraitLicense = regexp.MustCompile(`^https://creativecommons[.]org/licenses/(by|by-sa)/(2[.]0|2[.]5|3[.]0|4[.]0)$`)

func plainCredit(raw string, max int) string {
	plain := html.UnescapeString(creditTags.ReplaceAllString(raw, " "))
	plain = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, plain)
	plain = strings.Join(strings.Fields(plain), " ")
	if len([]rune(plain)) > max {
		return ""
	}
	return plain
}

type commonsImageDetails struct {
	Thumburl    string
	Extmetadata map[string]struct{ Value string }
}

func classifyPortraitFile(title string, item commonsImageDetails) *portraitLicense {
	if canonicalPortraitURL(item.Thumburl) == "" {
		return nil
	}
	meta := func(name string) string { return strings.TrimSpace(item.Extmetadata[name].Value) }
	if meta("Restrictions") != "" {
		return nil
	}
	link := strings.TrimSuffix(strings.Replace(meta("LicenseUrl"), "http://", "https://", 1), "/")
	short := meta("LicenseShortName")
	authorMarkup := meta("Attribution")
	if authorMarkup == "" {
		authorMarkup = meta("Artist")
	}
	author := plainCredit(authorMarkup, 200)
	creditMarkup := meta("Credit")
	credit := plainCredit(creditMarkup, 255)
	if authorMarkup != "" && author == "" || creditMarkup != "" && credit == "" {
		return nil
	}
	if credit == author {
		credit = ""
	}
	if link == "https://creativecommons.org/publicdomain/zero/1.0" {
		if short != "CC0" {
			return nil
		}
	} else {
		m := approvedPortraitLicense.FindStringSubmatch(link)
		if len(m) != 3 || short != "CC "+strings.ToUpper(m[1])+" "+m[2] || author == "" {
			return nil
		}
	}
	title = plainCredit(strings.TrimPrefix(title, "File:"), 240)
	if title == "" {
		return nil
	}
	source := url.URL{Scheme: "https", Host: "commons.wikimedia.org", Path: "/wiki/File:" + strings.ReplaceAll(title, " ", "_")}
	return &portraitLicense{Title: title, Author: author, License: short, LicenseURL: link + "/", Source: source.String(), Credit: credit}
}

// Preserve the creator, original source, license and conversion notes in
// the reusable PNG as well as in the profile photo details dialog.
func embedPortraitCredit(png []byte, license portraitLicense) []byte {
	const endSize = 12
	text := "Title: " + license.Title + "\nAuthor: " + license.Author + "\nCredit: " + license.Credit + "\nSource: " + license.Source + "\nLicense: " + license.License + " " + license.LicenseURL + "\nResized thumbnail, re-encoded as PNG."
	payload := []byte("Description\x00\x00\x00\x00\x00" + text)
	checksum := crc32.NewIEEE()
	checksum.Write([]byte("iTXt"))
	checksum.Write(payload)
	var out bytes.Buffer
	out.Write(png[:len(png)-endSize])
	_ = binary.Write(&out, binary.BigEndian, uint32(len(payload)))
	out.WriteString("iTXt")
	out.Write(payload)
	_ = binary.Write(&out, binary.BigEndian, checksum.Sum32())
	out.Write(png[len(png)-endSize:])
	return out.Bytes()
}

// Prefer the overwhelmingly larger locality for popular homonyms. Do not
// infer a country from a close or unmeasured tie.
func pickCity(cities []catalogEntity) (catalogEntity, bool) {
	if len(cities) == 1 {
		return cities[0], true
	}
	var winner catalogEntity
	var top, second int64
	for _, city := range cities {
		var pop int64
		for _, raw := range city.values("P1082") {
			var value struct{ Amount string }
			if json.Unmarshal(raw, &value) == nil {
				if size, err := strconv.ParseInt(value.Amount, 10, 64); err == nil && size > pop {
					pop = size
				}
			}
		}
		if pop == 0 {
			return catalogEntity{}, false
		}
		if pop > top {
			winner, top, second = city, pop, top
		} else if pop > second {
			second = pop
		}
	}
	return winner, top > 0 && top/10 >= second
}

var styleLookupNext atomic.Int64

func checkAppearance(ctx context.Context, owner string) (appearanceOptions, error) {
	if strings.HasPrefix(owner, "li") {
		return appearanceOptions{Custom: true}, nil
	}
	if !stylePublicHandle.MatchString(owner) {
		return appearanceOptions{}, nil
	}
	now := time.Now().UnixNano()
	old := styleLookupNext.Load()
	if now < old || !styleLookupNext.CompareAndSwap(old, now+int64(time.Second)) {
		return appearanceOptions{}, errors.New("lookup busy")
	}
	term := strings.ReplaceAll(owner, "_", " ")
	type geoRow struct {
		Name       string
		Feature    string `json:"feature_code"`
		Country    string `json:"country_code"`
		Population int64
	}
	var geo struct {
		Results    []geoRow
		Error      bool
		Generation *float64 `json:"generationtime_ms"`
	}
	var music struct {
		Count   *int
		Artists []struct {
			Name    string
			Aliases []struct{ Name string }
		}
	}
	request := func(host, path string, q url.Values, dest any) error {
		raw, err := catalogRequest(ctx, "https://"+host+path+"?"+q.Encode(), 256<<10)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, dest)
	}
	a := make(chan error, 1)
	go func() {
		a <- request("geocoding-api.open-meteo.com", "/v1/search", url.Values{"name": {term}, "count": {"30"}, "language": {"en"}}, &geo)
	}()
	e := request("musicbrainz.org", "/ws/2/artist", url.Values{"query": {`artist:"` + term + `"`}, "limit": {"20"}, "fmt": {"json"}}, &music)
	if other := <-a; other != nil || geo.Error || geo.Generation == nil || e != nil || music.Count == nil {
		return appearanceOptions{}, errors.New("catalog unavailable")
	}
	key := catalogKey(term)
	var city geoRow
	var second int64
	for _, v := range geo.Results {
		if catalogKey(v.Name) != key || !strings.HasPrefix(v.Feature, "PPL") || v.Population <= 0 {
			continue
		}
		if v.Population > city.Population {
			second = city.Population
			city = v
		} else if v.Population > second {
			second = v.Population
		}
	}
	musicians := 0
	for _, v := range music.Artists {
		match := catalogKey(v.Name) == key
		for _, alias := range v.Aliases {
			if catalogKey(alias.Name) == key {
				match = true
			}
		}
		if match {
			musicians++
		}
	}
	if city.Population > 0 && musicians == 0 && city.Population/10 >= second {
		if colors := placeTonesByCountry[city.Country]; len(colors) == 3 {
			return appearanceOptions{Palettes: catalogPalettes(colors)}, nil
		}
	}
	if city.Population == 0 && musicians == 1 {
		return appearanceOptions{Palettes: [][]string{
			{"#A882FF", "#FF69AC", "#FFBC8E"}, {"#FF5186", "#FFCD5D"}, {"#38C0F3", "#6E8AFF", "#BD85FF"},
			{"#4CD7B0", "#33ACE4"}, {"#F7C47F", "#EE859B", "#CB8DFF"},
		}}, nil
	}
	return appearanceOptions{}, nil
}

var stylePublicHandle = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)

func (s *service) refreshProfileOptions(ctx context.Context, sess session, primary string) (appearanceOptions, error) {
	ctxLookup, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	options, err := checkAppearance(ctxLookup, primary)
	if err != nil {
		return appearanceOptions{}, err
	}
	raw, _ := json.Marshal(options)
	result, err := s.db.ExecContext(ctx, `INSERT INTO profile_palette(owner,options,portrait_url,expires) SELECT ?,?,'',? WHERE EXISTS(SELECT 1 FROM sessions WHERE token=? AND owner=? AND expires>?) AND `+displayUsernameSQL+`=?
 ON CONFLICT(owner) DO UPDATE SET options=excluded.options,portrait_url='',expires=excluded.expires`, sess.owner, string(raw), s.stamp()+86400, sess.token, sess.owner, s.stamp(), sess.owner, sess.owner, primary)
	if err != nil {
		return appearanceOptions{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return appearanceOptions{}, errors.New("username changed")
	}
	return options, nil
}

func (s *service) previewProfilePalette(w http.ResponseWriter, r *http.Request) {
	s.profilePaletteEligibility(w, r)
}

func acceptedProfilePalette(colors []string, options appearanceOptions) bool {
	if len(colors) > 3 {
		return false
	}
	for i, color := range colors {
		if !huePattern.MatchString(color) {
			return false
		}
		colors[i] = strings.ToUpper(color)
	}
	if len(colors) == 0 || options.Custom {
		return true
	}
	for _, row := range options.Palettes {
		if strings.Join(row, ",") == strings.Join(colors, ",") {
			return true
		}
	}
	return false
}

func (s *service) saveProfilePalette(w http.ResponseWriter, r *http.Request) {
	session := active(r)
	owner := session.owner
	primary, err := displayUsername(r.Context(), s.db, owner)
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "profile-style-save:"+owner, 20, 3600) {
		return
	}
	var input struct {
		Username string
		Colors   []string
		Portrait bool
	}
	if !readJSON(w, r, 1024, &input) {
		return
	}
	if input.Username != owner {
		reject(w, 409, "username_changed")
		return
	}
	var options appearanceOptions
	var stored, portraitCredit string
	var portrait []byte
	err = s.db.QueryRowContext(r.Context(), `SELECT options,portrait,portrait_credit FROM profile_palette WHERE owner=?`, owner).Scan(&stored, &portrait, &portraitCredit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if err == nil {
		_ = json.Unmarshal([]byte(stored), &options)
	}
	options.Custom = strings.HasPrefix(primary, "li")
	keepPortrait := input.Portrait && len(portrait) > 0 && portraitCredit != ""
	if !acceptedProfilePalette(input.Colors, options) ||
		input.Portrait && !keepPortrait {
		reject(w, 400, "invalid_appearance")
		return
	}
	if !input.Portrait {
		portrait = nil
		portraitCredit = ""
	}
	raw, _ := json.Marshal(input.Colors)
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_palette(owner,colors,portrait,portrait_credit) SELECT ?,?,?,? WHERE EXISTS(SELECT 1 FROM sessions WHERE token=? AND owner=? AND expires>?) AND `+displayUsernameSQL+`=?
   ON CONFLICT(owner) DO UPDATE SET colors=excluded.colors,portrait=excluded.portrait,portrait_credit=excluded.portrait_credit`, owner, string(raw), portrait, portraitCredit, session.token, owner, s.stamp(), owner, owner, primary)
	if err != nil {
		internal(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		reject(w, 409, "username_changed")
		return
	}
	w.WriteHeader(204)
}

func normalizeASCIIUsername(raw string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, strings.TrimPrefix(strings.TrimSpace(raw), "@"))
}

// Refreshes only the authenticated primary username when cached eligibility is absent or expired.
func (s *service) profilePaletteEligibility(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	primary, err := displayUsername(r.Context(), s.db, owner)
	if err != nil {
		internal(w, err)
		return
	}
	if !s.limit(w, r, "profile-style-eligibility:"+owner, 120, 3600) {
		return
	}
	state := "unknown"
	var options appearanceOptions
	var raw, credit string
	var expires int64
	err = s.db.QueryRowContext(r.Context(), `SELECT options,expires,CASE WHEN portrait IS NOT NULL THEN portrait_credit ELSE '' END FROM profile_palette WHERE owner=?`, owner).Scan(&raw, &expires, &credit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if err == nil && json.Unmarshal([]byte(raw), &options) != nil {
		options = appearanceOptions{}
		expires = 0
	}
	options.Custom = strings.HasPrefix(primary, "li")
	options.Portrait = false
	options.PortraitDetails = nil
	if !options.Custom && expires <= s.stamp() {
		if fresh, err := s.refreshProfileOptions(r.Context(), active(r), primary); err == nil {
			options = fresh
			expires = s.stamp() + 86400
		}
	}
	if credit != "" {
		var chosen portraitLicense
		if json.Unmarshal([]byte(credit), &chosen) == nil {
			options.Portrait = true
			options.PortraitDetails = &chosen
		}
	}
	if options.Custom || len(options.Palettes) > 0 || options.Portrait && options.PortraitDetails != nil {
		state = "eligible"
	} else if expires > s.stamp() {
		state = "ineligible"
	}
	latest, err := displayUsername(r.Context(), s.db, owner)
	if err != nil {
		internal(w, err)
		return
	}
	if latest != primary {
		reject(w, 409, "username_changed")
		return
	}
	write(w, 200, struct {
		Eligibility string `json:"eligibility"`
		appearanceOptions
	}{state, options})
}
