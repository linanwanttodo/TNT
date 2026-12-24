# Operations

Requests must be bounded. The HTTP client times out after 30 seconds
(30000 ms) so slow upstreams fail over quickly during maintenance windows.
