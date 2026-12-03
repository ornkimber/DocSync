// @vitest-environment node
import {afterEach, describe, expect, it, vi} from 'vitest';
import {observeRedirect} from './redirect-observer';

const url = 'https://docs.example.org/guide';
const event = {url, method: 'GET', type: 'xmlhttprequest', tabId: -1, initiator: 'chrome-extension://test-id', requestId: 'owned'};

function start() {
  const before = {addListener: vi.fn<(callback: (event: unknown) => void, filter: unknown) => void>(), removeListener: vi.fn()};
  const headers = {addListener: vi.fn<(callback: (event: unknown) => void, filter: unknown, options: unknown) => void>(), removeListener: vi.fn()};
  vi.stubGlobal('chrome', {runtime: {getURL: () => 'chrome-extension://test-id/'}, webRequest: {onBeforeRequest: before, onHeadersReceived: headers}});
  const observer = observeRedirect(url);
  const onBefore = before.addListener.mock.calls[0]![0];
  const onHeaders = headers.addListener.mock.calls[0]![0];
  onBefore(event);
  return {observer, onBefore, onHeaders, before, headers};
}

describe('request-scoped redirect observation', () => {
  afterEach(() => {vi.unstubAllGlobals(); vi.useRealTimers();});

  it('accepts a correlated header event delivered after Fetch completed', async () => {
    const {observer, onBefore, onHeaders, before, headers} = start();
    const pending = observer.read(new AbortController().signal);
    const untouched = {get responseHeaders() {throw new Error('Unrelated headers read');}};
    onHeaders(Object.assign(Object.create(untouched), event, {tabId: 12}));
    onHeaders(Object.assign(Object.create(untouched), event, {statusCode: 200}));
    onHeaders({...event, requestId: 'other', statusCode: 302, responseHeaders: [{name: 'Location', value: '/wrong'}]});
    onHeaders({...event, statusCode: 302, responseHeaders: [{name: 'location', value: '/guide/'}]});
    expect(await pending).toEqual({status: 302, locations: ['/guide/'], ambiguous: false});
    expect(headers.addListener.mock.calls[0]!.slice(1)).toEqual([{urls: [url], types: ['xmlhttprequest']}, ['responseHeaders']]);
    observer.close();
    expect(before.removeListener).toHaveBeenCalledWith(onBefore);
    expect(headers.removeListener).toHaveBeenCalledWith(onHeaders);
  });

  it('rejects duplicate locations and concurrent matching requests', async () => {
    const {observer, onBefore, onHeaders} = start();
    const signal = new AbortController().signal;
    onHeaders({...event, statusCode: 302, responseHeaders: [{name: 'Location', value: '/one'}, {name: 'location', value: '/two'}]});
    expect((await observer.read(signal))?.ambiguous).toBe(true);
    onBefore({...event, requestId: 'another'});
    expect(await observer.read(signal)).toEqual({status: 0, locations: [], ambiguous: true});
    observer.close();
  });

  it('times out when Chrome does not deliver the redirect event', async () => {
    vi.useFakeTimers();
    const {observer} = start();
    const pending = observer.read(new AbortController().signal);
    await vi.runAllTimersAsync();
    expect(await pending).toBeUndefined();
    observer.close();
  });

  it('releases the wait when the acquisition is cancelled', async () => {
    const {observer} = start();
    const controller = new AbortController();
    const pending = observer.read(controller.signal);
    controller.abort();
    await expect(pending).rejects.toThrow();
    observer.close();
  });
});
