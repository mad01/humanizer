---
id: ai-library-concepts
label: likely_ai
bucket: ai
source: generated
license: generated for this eval
generator: google/gemini-3.8-flash via OpenRouter chat completions, 2026-12-28
words: 202
notes: Concepts page with bold lead-ins. Added for the clarity eval: limits become thresholds and actions become operations. Prompt was Write the concepts section of the docs for a rate limiting library. About 200 words. Output only the section, nothing else.
---
### Core Concepts

Understanding these fundamental concepts will help you configure and customize the rate limiter for your architecture.

**Identifiers (Keys)**
Rate limits are tracked against unique keys representing the client—typically an IP address, user ID, or API token. Granular key generation allows you to define distinct thresholds for public endpoints versus authenticated tiers.

**Limits and Windows**
A limit specifies the maximum number of permitted actions within a defined duration (e.g., 100 requests per minute). Depending on your chosen algorithm (such as Token Bucket or Sliding Window), quota may reset at rigid intervals or regenerate continuously to smooth out traffic spikes.

**Cost (Weight)**
Requests do not always consume equal resources. By assigning a variable cost to an action, computationally expensive operations can deplete more quota than lightweight ones, preventing resource exhaustion.

**Storage Backends**
Rate limiters require persistent state to track consumption across requests. You can use fast, in-memory storage for single-instance applications or distributed backends like Redis to synchronize counters across a multi-server cluster.

**Enforcement**
When a client exhausts their quota, the limiter triggers an enforcement action. By default, it rejects the operation immediately (e.g., HTTP 429 Too Many Requests) and returns retry-after metadata, though requests can also be throttled or queued.
