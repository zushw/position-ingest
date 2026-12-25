package main

import (
	"flag"
	"path"
	"strings"
)

// passed says whether a run proved that nothing it confirmed was lost. One that confirmed nothing proved nothing.
func passed(confirmed, lost, others, setAside int) bool {
	return confirmed > 0 && lost == 0 && others == 0 && setAside == 0
}

// command is what to type on the computer to run the same load again: the options given by hand, without the addresses
// that the service in compose.yaml gives. A report written under /report needs a folder of the computer mounted there,
// the one load/measure.sh uses.
func command(flags *flag.FlagSet) string {
	line, options := "docker compose run --rm", []string{}
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "target", "metrics", "mongo", "amqp":
			return
		case "report":
			if path.Dir(f.Value.String()) == "/report" {
				line += " -v ./results:/report"
			}
		}
		options = append(options, "-"+f.Name+" "+f.Value.String())
	})
	return line + " loadgen " + strings.Join(options, " ")
}
