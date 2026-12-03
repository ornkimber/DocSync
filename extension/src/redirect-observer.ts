export interface RedirectHeaders {
  status: number;
  locations: string[];
  ambiguous: boolean;
}

export interface RedirectObservation {
  read(signal: AbortSignal): RedirectHeaders | undefined | Promise<RedirectHeaders | undefined>;
  close(): void;
}

const HEADER_WAIT_MS = 1000;

export function observeRedirect(url: string): RedirectObservation {
  const unavailable = {read: () => undefined, close() {}};
  if (typeof chrome === 'undefined' || !chrome.webRequest?.onBeforeRequest || !chrome.webRequest.onHeadersReceived) return unavailable;

  let result: RedirectHeaders | undefined;
  let requestID: string | undefined;
  let wake: (() => void) | undefined;
  const initiator = chrome.runtime.getURL('').replace(/\/$/, '');
  type RequestDetails = Pick<chrome.webRequest.WebRequestDetails, 'url' | 'method' | 'type' | 'tabId' | 'initiator'>;
  const eligible = (event: RequestDetails) =>
    event.url === url && event.method === 'GET' && event.type === 'xmlhttprequest' &&
    event.tabId === -1 && event.initiator === initiator;

  const before = (event: chrome.webRequest.OnBeforeRequestDetails): undefined => {
    if (!eligible(event)) return;
    if (requestID && requestID !== event.requestId) {
      result = {status: 0, locations: [], ambiguous: true};
      wake?.();
      return;
    }
    requestID = event.requestId;
  };
  const headers = (event: chrome.webRequest.OnHeadersReceivedDetails): undefined => {
    if (!eligible(event) || event.requestId !== requestID || result?.ambiguous) return;
    if (event.statusCode < 300 || event.statusCode >= 400) return;
    const locations = (event.responseHeaders || []).filter(header => header.name.toLowerCase() === 'location');
    result = {
      status: event.statusCode,
      locations: locations.map(header => header.value || ''),
      ambiguous: locations.length > 1 || locations.some(header => header.value === undefined || header.binaryValue !== undefined),
    };
    wake?.();
  };
  const filter: chrome.webRequest.RequestFilter = {urls: [url], types: ['xmlhttprequest']};
  const close = () => {
    chrome.webRequest.onBeforeRequest.removeListener(before);
    chrome.webRequest.onHeadersReceived.removeListener(headers);
    wake?.();
  };

  // The Fetch promise and a nonblocking webRequest event are delivered independently.
  // Wait only for redirects. Cancellation and the original job deadline still apply.
  const read = async (signal: AbortSignal) => {
    signal.throwIfAborted();
    if (!result) {
      await new Promise<void>(resolve => {
        const finish = () => {
          clearTimeout(timeout);
          signal.removeEventListener('abort', finish);
          wake = undefined;
          resolve();
        };
        const timeout = setTimeout(finish, HEADER_WAIT_MS);
        wake = finish;
        signal.addEventListener('abort', finish, {once: true});
      });
    }
    signal.throwIfAborted();
    return result;
  };
  try {
    chrome.webRequest.onBeforeRequest.addListener(before, filter);
    chrome.webRequest.onHeadersReceived.addListener(headers, filter, ['responseHeaders']);
    return {read, close};
  } catch {
    close();
    return unavailable;
  }
}
