package dgrrws

import "errors"

func New(driver string, public bool) (Transport, error) {
	if driver != "" && driver != "dgrr" {
		return Transport{}, errors.New("WS_DRIVER must be dgrr")
	}
	return Transport{Text: public}, nil
}
