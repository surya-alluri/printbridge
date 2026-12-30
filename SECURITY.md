# Security policy

PrintBridge is designed to stay inside your home network:

- It listens on localhost by default.
- Access from other devices is opt-in and can require a PIN.
- Files are never uploaded to a server or stored by PrintBridge: temporary copies are deleted immediately after printing, no print history is kept on disk, and there is no telemetry.

## Reporting a vulnerability

Please do not open a public issue for a security problem. Use GitHub's
private vulnerability reporting on this repository (Security tab), or
open a discussion asking for a private contact route without including
exploit details.

Include the PrintBridge version, your Linux distribution, and steps to
reproduce. You will get an acknowledgement and a fix or mitigation plan.
