import zlib,struct,base64
def png(w,h,rgb):
    raw=b''.join(b'\x00'+bytes(rgb)*w for _ in range(h))
    def ch(t,d): c=struct.pack('>I',len(d))+t+d; return c+struct.pack('>I',zlib.crc32(t+d)&0xffffffff)
    return b'\x89PNG\r\n\x1a\n'+ch(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+ch(b'IDAT',zlib.compress(raw))+ch(b'IEND',b'')
b64=base64.b64encode(png(60,40,(200,30,30))).decode()
img=lambda name,extra,anchor,w,h:f'''<draw:frame draw:name="{name}" text:anchor-type="{anchor}" svg:width="{w}" svg:height="{h}" {extra}><draw:image><office:binary-data>{b64}</office:binary-data></draw:image></draw:frame>'''
NS='''xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" xmlns:xlink="http://www.w3.org/1999/xlink" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:presentation="urn:oasis:names:tc:opendocument:xmlns:presentation:1.0" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:meta="urn:oasis:names:tc:opendocument:xmlns:meta:1.0" xmlns:number="urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0" office:version="1.3"'''
doc=f'''<?xml version="1.0" encoding="UTF-8"?>
<office:document {NS} office:mimetype="application/vnd.oasis.opendocument.text">
<office:font-face-decls><style:font-face style:name="Zapfino Custom" svg:font-family="'Zapfino Custom'"/></office:font-face-decls>
<office:styles>
<style:style style:name="Standard" style:family="paragraph"><style:text-properties style:font-name="Zapfino Custom" fo:font-size="11pt"/></style:style>
<style:style style:name="Heading_20_1" style:display-name="Heading 1" style:family="paragraph" style:next-style-name="Standard"><style:paragraph-properties fo:margin-top="0.2in" fo:margin-bottom="0.1in"/><style:text-properties fo:font-size="20pt" fo:font-weight="bold" fo:color="#1f4e79"/></style:style>
<style:style style:name="Quote" style:family="paragraph"><style:paragraph-properties fo:margin-left="0.5in" fo:border-left="2pt solid #888888" fo:padding-left="0.1in"/><style:text-properties fo:font-style="italic"/></style:style>
<text:list-style style:name="Num"><text:list-level-style-number text:level="1" style:num-format="1" style:num-suffix="."><style:list-level-properties text:space-before="0.25in" text:min-label-width="0.25in"/></text:list-level-style-number></text:list-style>
</office:styles>
<office:automatic-styles>
<style:page-layout style:name="pm1"><style:page-layout-properties fo:page-width="11.69in" fo:page-height="8.27in" style:print-orientation="landscape" fo:margin-top="0.6in" fo:margin-bottom="0.7in" fo:margin-left="1.25in" fo:margin-right="0.8in"/><style:header-style><style:header-footer-properties fo:min-height="0.3in"/></style:header-style><style:footer-style/></style:page-layout>
<style:style style:name="fl" style:family="graphic"><style:graphic-properties style:wrap="parallel" style:horizontal-pos="right" style:horizontal-rel="page" style:vertical-pos="from-top" style:vertical-rel="page" svg:x="6in" svg:y="1.5in"/></style:style>
<style:style style:name="inl" style:family="graphic"><style:graphic-properties style:wrap="none" style:vertical-pos="top" style:vertical-rel="baseline"/></style:style>
<style:style style:name="colA" style:family="table-column"><style:table-column-properties style:column-width="1in"/></style:style>
<style:style style:name="colB" style:family="table-column"><style:table-column-properties style:column-width="3.5in"/></style:style>
<style:style style:name="row1" style:family="table-row"><style:table-row-properties style:row-height="0.6in" style:use-optimal-row-height="false"/></style:style>
<style:style style:name="cell" style:family="table-cell"><style:table-cell-properties fo:border="1.5pt solid #2e75b6" fo:padding="0.05in" fo:background-color="#ddebf7"/></style:style>
<style:style style:name="tbl" style:family="table"><style:table-properties style:width="4.5in"/></style:style>
<style:style style:name="Bold" style:family="text"><style:text-properties fo:font-weight="bold" fo:color="#c00000"/></style:style>
<style:style style:name="centered" style:family="paragraph" style:parent-style-name="Standard"><style:paragraph-properties fo:text-align="center" fo:line-height="150%" fo:text-indent="0.3in"/></style:style>
<text:list-style style:name="Bul"><text:list-level-style-bullet text:level="1" text:bullet-char="•"/></text:list-style>
<style:style style:name="Hd" style:family="paragraph" style:parent-style-name="Standard"/>
</office:automatic-styles>
<office:master-styles><style:master-page style:name="Standard" style:page-layout-name="pm1"><style:header><text:p>Header text <text:page-number/></text:p></style:header><style:footer><text:p>Footer: page <text:page-number/> of <text:page-count/></text:p></style:footer></style:master-page></office:master-styles>
<office:body><office:text>
<text:tracked-changes><text:changed-region text:id="c1"><text:insertion><office:change-info><dc:creator>Jeff</dc:creator><dc:date>2026-12-01T10:00:00</dc:date></office:change-info></text:insertion></text:changed-region></text:tracked-changes>
<text:p text:style-name="Heading_20_1">Quarterly report</text:p>
<text:p text:style-name="Standard">Body in an unknown font with <text:span text:style-name="Bold">bold red</text:span>, a <text:a xlink:href="https://example.com/x" xlink:type="simple">hyperlink</text:a>, a floating picture {img("float","","paragraph","1.5in","1in").replace('draw:name="float"','draw:name="float" draw:style-name="fl"')} and an inline picture {img("inl","","as-char","0.8in","0.5in").replace('draw:name="inl"','draw:name="inl" draw:style-name="inl"')} here.<office:annotation><dc:creator>Eric</dc:creator><dc:date>2026-12-02T09:00:00</dc:date><text:p>Check this number</text:p></office:annotation></text:p>
<text:p text:style-name="centered">Centered, 1.5 line spacing, first line indent.</text:p>
<text:p text:style-name="Quote">A quoted block with a left border.</text:p>
<text:list text:style-name="Num"><text:list-item><text:p>First numbered</text:p></text:list-item><text:list-item><text:p>Second numbered</text:p></text:list-item></text:list>
<text:list text:style-name="Bul"><text:list-item><text:p>Bullet one</text:p></text:list-item></text:list>
<table:table table:name="T1" table:style-name="tbl"><table:table-column table:style-name="colA"/><table:table-column table:style-name="colB"/>
<table:table-row table:style-name="row1"><table:table-cell table:style-name="cell" table:number-columns-spanned="2"><text:p>Merged across</text:p></table:table-cell><table:covered-table-cell/></table:table-row>
<table:table-row><table:table-cell table:style-name="cell"><text:p>narrow</text:p></table:table-cell><table:table-cell table:style-name="cell"><text:p>wide column</text:p></table:table-cell></table:table-row></table:table>
<text:p text:style-name="Standard"><draw:frame draw:name="tb" text:anchor-type="paragraph" svg:width="2in" svg:height="0.8in" svg:x="4in" svg:y="0.1in"><draw:text-box><text:p>Text box content</text:p></draw:text-box></draw:frame>Paragraph with a text box anchored.</text:p>
<text:table-of-content text:name="TOC"><text:table-of-content-source text:outline-level="3"/><text:index-body><text:p>1 Quarterly report</text:p></text:index-body></text:table-of-content>
<text:p text:style-name="Standard">Date field <text:date style:data-style-name="N" text:fixed="true">2026-12-26</text:date> end.</text:p>
</office:text></office:body></office:document>'''
open('feature.fodt','w').write(doc)

# slides
dr=f'''<?xml version="1.0" encoding="UTF-8"?>
<office:document {NS} office:mimetype="application/vnd.oasis.opendocument.presentation">
<office:font-face-decls><style:font-face style:name="Zapfino Custom" svg:font-family="'Zapfino Custom'"/></office:font-face-decls>
<office:automatic-styles>
<style:page-layout style:name="pm1"><style:page-layout-properties fo:page-width="10in" fo:page-height="5.625in" fo:margin-top="0in" fo:margin-bottom="0in" fo:margin-left="0in" fo:margin-right="0in"/></style:page-layout>
<style:style style:name="dp1" style:family="drawing-page"><style:drawing-page-properties presentation:transition-type="automatic" presentation:transition-speed="medium" draw:fill="solid" draw:fill-color="#fff2cc"/></style:style>
<style:style style:name="gr1" style:family="graphic"><style:graphic-properties draw:fill="solid" draw:fill-color="#70ad47" draw:stroke="solid" svg:stroke-color="#375623" svg:stroke-width="0.04in"/></style:style>
<style:style style:name="t1" style:family="paragraph"><style:text-properties style:font-name="Zapfino Custom" fo:font-size="28pt" fo:font-weight="bold" fo:color="#1f3864"/></style:style>
<style:style style:name="tbc" style:family="table-column"><style:table-column-properties style:column-width="1.5in"/></style:style>
<style:style style:name="tbc2" style:family="table-column"><style:table-column-properties style:column-width="3in"/></style:style>
<style:style style:name="tbr" style:family="table-row"><style:table-row-properties style:row-height="0.5in"/></style:style>
</office:automatic-styles>
<office:master-styles><style:master-page style:name="Default" style:page-layout-name="pm1" draw:style-name="dp1">
<draw:frame presentation:style-name="gr1" draw:layer="backgroundobjects" svg:width="10in" svg:height="0.3in" svg:x="0in" svg:y="5.3in"><draw:text-box><text:p>Master footer band</text:p></draw:text-box></draw:frame></style:master-page></office:master-styles>
<office:body><office:presentation>
<draw:page draw:name="One" draw:style-name="dp1" draw:master-page-name="Default">
<draw:frame draw:style-name="gr1" svg:width="8in" svg:height="1in" svg:x="1in" svg:y="0.3in" presentation:class="title"><draw:text-box><text:p text:style-name="t1">Title in unknown font</text:p></draw:text-box></draw:frame>
<draw:custom-shape draw:style-name="gr1" svg:width="2in" svg:height="1.2in" svg:x="1in" svg:y="2in" draw:transform="rotate (0.5) translate (1in 2in)"><text:p>Rotated shape</text:p><draw:enhanced-geometry draw:type="ellipse"/></draw:custom-shape>
<draw:frame svg:width="2in" svg:height="1.3in" svg:x="4in" svg:y="2in"><draw:image><office:binary-data>{b64}</office:binary-data></draw:image></draw:frame>
<draw:frame svg:width="4.5in" svg:height="1in" svg:x="4in" svg:y="3.6in"><table:table><table:table-column table:style-name="tbc"/><table:table-column table:style-name="tbc2"/><table:table-row table:style-name="tbr"><table:table-cell table:number-columns-spanned="2"><text:p>merged</text:p></table:table-cell><table:covered-table-cell/></table:table-row><table:table-row table:style-name="tbr"><table:table-cell><text:p>a</text:p></table:table-cell><table:table-cell><text:p>b</text:p></table:table-cell></table:table-row></table:table></draw:frame>
<draw:line svg:x1="0.5in" svg:y1="4.8in" svg:x2="3in" svg:y2="4.8in" draw:style-name="gr1"/>
<presentation:notes><draw:frame presentation:class="notes"><draw:text-box><text:p>Speaker notes here</text:p></draw:text-box></draw:frame></presentation:notes>
</draw:page>
<draw:page draw:name="Two" draw:master-page-name="Default"><draw:frame svg:width="8in" svg:height="1in" svg:x="1in" svg:y="1in"><draw:text-box><text:p>Second slide <text:a xlink:href="https://example.com" xlink:type="simple">link</text:a></text:p></draw:text-box></draw:frame></draw:page>
</office:presentation></office:body></office:document>'''
open('feature.fodp','w').write(dr)
