package main

import "testing"

const sampleFeed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015" xmlns:media="http://search.yahoo.com/mrss/" xmlns="http://www.w3.org/2005/Atom">
 <title>Some Channel</title>
 <entry>
  <id>yt:video:abc123def45</id>
  <yt:videoId>abc123def45</yt:videoId>
  <title>Cool edit #shorts</title>
  <published>2026-12-13T10:00:00+00:00</published>
  <media:group>
   <media:title>Cool edit #shorts</media:title>
   <media:thumbnail url="https://i2.ytimg.com/vi/abc123def45/hqdefault.jpg" width="480" height="360"/>
   <media:community><media:statistics views="12345"/></media:community>
  </media:group>
 </entry>
</feed>`

func TestParseYTFeed(t *testing.T) {
	f, err := parseYTFeed([]byte(sampleFeed))
	if err != nil || f.Name != "Some Channel" || len(f.Videos) != 1 {
		t.Fatal(err, f)
	}
	v := f.Videos[0]
	if v.ID != "abc123def45" || v.Views != 12345 || v.Thumb == "" || v.At == 0 {
		t.Fatal(v)
	}
}

func TestYoutubeIDPath(t *testing.T) {
	id, err := youtubeID("https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv")
	if err != nil || id != "UCabcdefghijklmnopqrstuv" {
		t.Fatal(id, err)
	}
}
