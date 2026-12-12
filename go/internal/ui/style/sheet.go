// Package style resolves the generated selector program in specificity and source order.
//
//go:generate node compile.mjs
package style

import "encoding/json"

type test struct {
	Op  string
	Any []rule
}
type rule struct {
	Tests      []test
	Conditions []string
	Decl       [][2]string
}

var program struct {
	Rules  []rule
	Colors [2]string
	Pulse  [][3]float64
}

func init() {
	if err := json.Unmarshal([]byte(sheet), &program); err != nil {
		panic(err)
	}
}
