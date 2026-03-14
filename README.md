# localdev

Localdev provides the developers a way to run a complicated harness without any requirement
for Kubernetes and/or complicated scripting. It also provides a nice UI for local development 
utilizing Otel Collector to collect logs and metrics.

## Documentation

The main documentation will be available at [https://docs.localdev.build](https://docs.localdev.build). 
The content is TBD.

## Development documentation

The development requires a few steps. The first one is to install an OpenTelemetry Collector Builder (OCB)
to generate the default `localdevcollector`. The same collector is then distributed with the localdev. 
Read and run the `install.sh` script, this downloads a specific version OCB which works with Localdev.

### Extra Third-Party Documentation

 - https://github.com/open-telemetry/opentelemetry-go-contrib/tree/main/bridges
 - https://github.com/open-telemetry/opentelemetry-proto/tree/main/examples
 - https://github.com/open-telemetry/opentelemetry-collector-contrib/blob/main/pkg/stanza/docs/types/parsers.md

## LICENSE 

Currently, the license is unspecified, and thus the codebase shall be treated as such (I (@PeterBocan) am retaining all the copyrights; no reproduction, distribution, or creating derivates is permitted for now) the repository shall be treated as code-available). These restrictions will be in place until I have made up my mind about licensing.

This is down to the GitHub using publicly accessible repos for its AI training. I don't feel good about the GitHub Copilot situation.