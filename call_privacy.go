package main

import "net/http"

func (s *service) callAudienceAllows(r *http.Request, callee, caller string) (bool, error) {
	prefs, err := s.readProfilePrivacy(r.Context(), callee)
	if err != nil {
		return false, err
	}
	return s.profileAudienceAllows(r.Context(), callee, caller, prefs.Calls)
}
