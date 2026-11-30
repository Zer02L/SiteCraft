package ai

import (
	"sync"
	"testing"
	"time"
)

func TestBuildHTTPClient_CachesClientAndTransport(t *testing.T) {
	ClearHTTPClientCache()
	t.Cleanup(ClearHTTPClientCache)

	c1 := buildHTTPClient("", 90*time.Second)
	c2 := buildHTTPClient("", 90*time.Second)
	if c1 != c2 {
		t.Fatalf("expected identical cached *http.Client for same proxy and timeout")
	}
	if c1.Transport != c2.Transport {
		t.Fatalf("expected identical cached *http.Transport")
	}

	// Same proxy with different timeout reuses the underlying Transport
	c3 := buildHTTPClient("", 30*time.Second)
	if c3 == c1 {
		t.Fatalf("expected distinct *http.Client for different timeout")
	}
	if c3.Transport != c1.Transport {
		t.Fatalf("expected shared *http.Transport across timeouts for same proxy")
	}

	// Distinct proxy gets distinct Transport
	cProxy := buildHTTPClient("http://127.0.0.1:8888", 90*time.Second)
	if cProxy.Transport == c1.Transport {
		t.Fatalf("expected distinct *http.Transport for proxy URL")
	}
}

func TestGigaChat_CachesTLSHTTPClient(t *testing.T) {
	ClearHTTPClientCache()
	t.Cleanup(ClearHTTPClientCache)

	p1, err := NewProvider(Config{Provider: "gigachat", APIKey: "dummy"})
	if err != nil {
		t.Fatalf("NewProvider 1: %v", err)
	}
	p2, err := NewProvider(Config{Provider: "gigachat", APIKey: "dummy"})
	if err != nil {
		t.Fatalf("NewProvider 2: %v", err)
	}

	g1, ok1 := p1.(*GigaChatClient)
	g2, ok2 := p2.(*GigaChatClient)
	if !ok1 || !ok2 {
		t.Fatalf("expected *GigaChatClient instances")
	}
	if g1.httpClient != g2.httpClient {
		t.Errorf("expected GigaChatClient to reuse cached TLS *http.Client")
	}
	if g1.httpClient.Transport != g2.httpClient.Transport {
		t.Errorf("expected GigaChatClient to reuse cached TLS *http.Transport")
	}
}

func TestBuildHTTPClient_ConcurrencyRace(t *testing.T) {
	ClearHTTPClientCache()
	t.Cleanup(ClearHTTPClientCache)

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			proxy := ""
			if idx%4 == 0 {
				proxy = "http://127.0.0.1:3128"
			}
			c := buildHTTPClient(proxy, 90*time.Second)
			if c == nil || c.Transport == nil {
				t.Errorf("expected non-nil pooled client and transport")
			}
			_, _ = NewProvider(Config{Provider: "gigachat", APIKey: "k", ProxyURL: proxy})
		}(i)
	}
	wg.Wait()
}
