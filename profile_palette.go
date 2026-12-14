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
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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

func catalogJSON(ctx context.Context, host string, q url.Values, out any) error {
	q.Set("format", "json")
	q.Set("formatversion", "2")
	q.Set("maxlag", "5")
	raw, err := catalogRequest(ctx, "https://"+host+"/w/api.php?"+q.Encode(), 3<<20)
	if err != nil {
		return err
	}
	var envelope struct{ Error json.RawMessage }
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	if len(envelope.Error) != 0 {
		return errors.New("catalog unavailable")
	}
	return json.Unmarshal(raw, out)
}

var placeTonesByCountry = map[string][]string{
	"Q16": {"#D91D36", "#F9FAFF", "#A90025"}, "Q30": {"#D12247", "#F6F5FA", "#294792"},
	"Q145": {"#263E88", "#F6F7FF", "#D32049"}, "Q142": {"#2947A1", "#F8F7FF", "#E02E53"},
	"Q183": {"#383239", "#DC3548", "#FFCD48"}, "Q159": {"#F7F9FF", "#3263CB", "#E33456"},
	"Q212": {"#2868CD", "#FFCF36", "#164DB5"}, "Q17": {"#F7F6F9", "#D82D56", "#A8143B"},
	"Q148": {"#C72B3D", "#FFDA55", "#A11D30"}, "Q668": {"#F88942", "#F9F7F0", "#279050"},
	"Q155": {"#128655", "#F0CF41", "#28469D"}, "Q96": {"#158966", "#F6F7EF", "#D2384C"},
	"Q38": {"#169965", "#F9FCF5", "#D13656"}, "Q29": {"#CE2741", "#F1CC43", "#A71E39"},
	"Q45": {"#1E8954", "#CA2E46", "#FFD847"}, "Q408": {"#284590", "#F1F4FF", "#D82C52"},
	"Q884": {"#F9F9FD", "#D44159", "#2861AC"}, "Q43": {"#CD2542", "#FBF5F7", "#AE213D"},
	"Q232": {"#31A9C9", "#FBCB32", "#167499"}, "Q36": {"#F9F8FF", "#DD2E55", "#B9204B"},
	"Q55": {"#CA3347", "#FAFAFF", "#2A5594"}, "Q39": {"#CB2346", "#F8F6FB", "#9A1933"},
	"Q34": {"#2361A0", "#F8C83A", "#1D528F"}, "Q20": {"#D63557", "#F8F6FC", "#2D437B"},
	"Q33": {"#F1F6FB", "#2B5696", "#4473BE"}, "Q35": {"#C22D54", "#FCF8F9", "#AD234C"},
	"Q40": {"#DB3456", "#FCF9FC", "#BA2348"}, "Q801": {"#F8FAFD", "#3571BC", "#1649AE"},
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

func catalogPortrait(ctx context.Context, entity catalogEntity) (string, *portraitLicense) {
	var titles []string
	for _, raw := range entity.values("P18") {
		var name string
		if json.Unmarshal(raw, &name) != nil || len(name) > 240 || name == "" || strings.ContainsAny(name, "|<>") {
			continue
		}
		titles = append(titles, "File:"+name)
		if len(titles) == 3 {
			break
		}
	}
	if len(titles) == 0 {
		return "", nil
	}
	var reply struct {
		Query struct {
			Pages []struct {
				Title     string
				Imageinfo []commonsImageDetails
			}
		}
	}
	err := catalogJSON(ctx, "commons.wikimedia.org", url.Values{"action": {"query"}, "prop": {"imageinfo"},
		"iiprop": {"url|extmetadata"}, "iiurlwidth": {"256"}, "iiurlheight": {"256"},
		"iiextmetadatafilter": {"LicenseUrl|LicenseShortName|Restrictions|Artist|Attribution|Credit"},
		"titles":              {strings.Join(titles, "|")}}, &reply)
	if err != nil {
		return "", nil
	}
	for _, page := range reply.Query.Pages {
		if !strings.HasPrefix(page.Title, "File:") || len(page.Imageinfo) != 1 {
			continue
		}
		item := page.Imageinfo[0]
		if license := classifyPortraitFile(page.Title, item); license != nil {
			return canonicalPortraitURL(item.Thumburl), license
		}
	}
	return "", nil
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

func checkAppearance(ctx context.Context, owner string) (appearanceOptions, error) {
	if strings.HasPrefix(owner, "li") {
		return appearanceOptions{Custom: true}, nil
	}
	term := strings.TrimSpace(strings.ReplaceAll(owner, "_", " "))
	key := catalogKey(term)
	if len(key) < 3 || !strings.ContainsAny(key, "abcdefghijklmnopqrstuvwxyz") {
		return appearanceOptions{}, nil
	}
	var results struct{ Search []struct{ ID string } }
	if err := catalogJSON(ctx, "www.wikidata.org", url.Values{"action": {"wbsearchentities"}, "search": {term},
		"language": {"en"}, "uselang": {"en"}, "type": {"item"}, "limit": {"12"}}, &results); err != nil {
		return appearanceOptions{}, err
	}
	ids := make([]string, 0, len(results.Search))
	for _, result := range results.Search {
		if catalogID.MatchString(result.ID) {
			ids = append(ids, result.ID)
		}
	}
	if len(ids) == 0 {
		return appearanceOptions{}, nil
	}
	var detail struct{ Entities map[string]catalogEntity }
	if err := catalogJSON(ctx, "www.wikidata.org", url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")},
		"props": {"labels|aliases|claims"}, "languages": {"en|mul"}}, &detail); err != nil {
		return appearanceOptions{}, err
	}
	var cities, artists []catalogEntity
	for _, id := range ids {
		entity, exists := detail.Entities[id]
		if !exists || !entity.exact(key) {
			continue
		}
		city := entity.has("P31", "Q515", "Q3957", "Q1549591", "Q15284", "Q7930989", "Q200250", "Q51929311", "Q5119")
		artist := entity.has("P31", "Q215380", "Q5741069", "Q2088357", "Q1267289", "Q105756498") ||
			entity.has("P31", "Q5") && entity.has("P106", "Q639669", "Q177220", "Q36834", "Q753110", "Q2252262", "Q130857", "Q488205")
		if city && !artist {
			cities = append(cities, entity)
		}
		if artist && !city {
			artists = append(artists, entity)
		}
	}
	if len(cities) != 0 && len(artists) != 0 || len(artists) > 1 {
		return appearanceOptions{}, nil
	}
	if len(cities) != 0 {
		city, ok := pickCity(cities)
		if !ok {
			return appearanceOptions{}, nil
		}
		var chosen []string
		for country, colors := range placeTonesByCountry {
			if city.has("P17", country) {
				if len(chosen) != 0 {
					return appearanceOptions{}, nil
				}
				chosen = colors
			}
		}
		if len(chosen) != 0 {
			return appearanceOptions{Palettes: catalogPalettes(chosen)}, nil
		}
		return appearanceOptions{}, nil
	}
	if len(artists) == 0 {
		return appearanceOptions{}, nil
	}
	portrait, license := catalogPortrait(ctx, artists[0])
	return appearanceOptions{Palettes: [][]string{
		{"#A882FF", "#FF69AC", "#FFBC8E"}, {"#FF5186", "#FFCD5D"}, {"#38C0F3", "#6E8AFF", "#BD85FF"},
		{"#4CD7B0", "#33ACE4"}, {"#F7C47F", "#EE859B", "#CB8DFF"},
	}, Portrait: portrait != "", PortraitURL: portrait, PortraitDetails: license}, nil
}

func (s *service) previewProfilePalette(w http.ResponseWriter, r *http.Request) {
	session := active(r)
	owner := session.owner
	if !s.limit(w, r, "profile-style:"+owner, 6, 3600) || !s.limit(w, r, "profile-style-catalog", 90, 3600) {
		return
	}
	var options appearanceOptions
	var stored, portrait string
	var expires int64
	err := s.db.QueryRowContext(r.Context(), `SELECT options,portrait_url,expires FROM profile_palette WHERE owner=?`, owner).Scan(&stored, &portrait, &expires)
	if err == nil && expires > s.stamp() && json.Unmarshal([]byte(stored), &options) == nil {
		write(w, 200, options)
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	options, err = checkAppearance(ctx, owner)
	if err != nil {
		reject(w, 503, "appearance_unavailable")
		return
	}
	raw, _ := json.Marshal(options)
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_palette(owner,options,portrait_url,expires) SELECT ?,?,?,? WHERE EXISTS(SELECT 1 FROM sessions WHERE token=? AND owner=? AND expires>?)
   ON CONFLICT(owner) DO UPDATE SET options=excluded.options,portrait_url=excluded.portrait_url,expires=excluded.expires`,
		owner, string(raw), options.PortraitURL, s.stamp()+86400, session.token, owner, s.stamp())
	if err != nil {
		internal(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		reject(w, 409, "username_changed")
		return
	}
	write(w, 200, options)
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
	var stored, portraitURL, portraitCredit string
	var portrait []byte
	var expires int64
	err := s.db.QueryRowContext(r.Context(), `SELECT options,portrait_url,expires,portrait,portrait_credit FROM profile_palette WHERE owner=?`, owner).Scan(&stored, &portraitURL, &expires, &portrait, &portraitCredit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if err == nil {
		_ = json.Unmarshal([]byte(stored), &options)
	}
	options.Custom = strings.HasPrefix(owner, "li")
	keepPortrait := input.Portrait && len(portrait) > 0 && portraitCredit != ""
	if !acceptedProfilePalette(input.Colors, options) ||
		input.Portrait && !keepPortrait && (expires <= s.stamp() || !options.Portrait || options.PortraitDetails == nil || !safePortraitURL(portraitURL)) {
		reject(w, 400, "invalid_appearance")
		return
	}
	if !input.Portrait {
		portrait = nil
		portraitCredit = ""
	}
	if input.Portrait && !keepPortrait {
		raw, err := catalogRequest(r.Context(), portraitURL, 480<<10)
		if err != nil {
			reject(w, 503, "appearance_unavailable")
			return
		}
		config, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || config.Width < 24 || config.Height < 24 || config.Width > 512 || config.Height > 512 {
			reject(w, 503, "appearance_unavailable")
			return
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			reject(w, 503, "appearance_unavailable")
			return
		}
		var safe bytes.Buffer
		if err = png.Encode(&safe, img); err != nil {
			internal(w, err)
			return
		}
		portrait = embedPortraitCredit(safe.Bytes(), *options.PortraitDetails)
		data, _ := json.Marshal(options.PortraitDetails)
		portraitCredit = string(data)
	}
	raw, _ := json.Marshal(input.Colors)
	res, err := s.db.ExecContext(r.Context(), `INSERT INTO profile_palette(owner,colors,portrait,portrait_credit) SELECT ?,?,?,? WHERE EXISTS(SELECT 1 FROM sessions WHERE token=? AND owner=? AND expires>?)
   ON CONFLICT(owner) DO UPDATE SET colors=excluded.colors,portrait=excluded.portrait,portrait_credit=excluded.portrait_credit`, owner, string(raw), portrait, portraitCredit, session.token, owner, s.stamp())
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

// Reports an owner's cached status without consulting an external catalog.
func (s *service) profilePaletteEligibility(w http.ResponseWriter, r *http.Request) {
	owner := active(r).owner
	if !s.limit(w, r, "profile-style-eligibility:"+owner, 120, 3600) {
		return
	}
	state := "unknown"
	var options appearanceOptions
	var raw, credit string
	var expires int64
	err := s.db.QueryRowContext(r.Context(), `SELECT options,expires,CASE WHEN portrait IS NOT NULL THEN portrait_credit ELSE '' END FROM profile_palette WHERE owner=?`, owner).Scan(&raw, &expires, &credit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internal(w, err)
		return
	}
	if err == nil && json.Unmarshal([]byte(raw), &options) != nil {
		options = appearanceOptions{}
		expires = 0
	}
	options.Custom = strings.HasPrefix(owner, "li")
	if expires <= s.stamp() {
		options.Portrait = false
		options.PortraitDetails = nil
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
	write(w, 200, struct {
		Eligibility string `json:"eligibility"`
		appearanceOptions
	}{state, options})
}
