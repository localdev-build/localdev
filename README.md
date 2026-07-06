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

## Code of Conduct

Please adhere to the Code of Conduct as outlined in the [CODE OF CONDUCT](./CODE_OF_CONDUCT.md). 

### Extra Third-Party Documentation

 - https://github.com/open-telemetry/opentelemetry-go-contrib/tree/main/bridges
 - https://github.com/open-telemetry/opentelemetry-proto/tree/main/examples
 - https://github.com/open-telemetry/opentelemetry-collector-contrib/blob/main/pkg/stanza/docs/types/parsers.md

Installing of OpenTelemetry Collector Builder (O)
