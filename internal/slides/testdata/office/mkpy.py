import sys, io
from pptx import Presentation
from pptx.util import Inches, Pt
from docx import Document
from docx.shared import Inches as DI
from PIL import Image
def png(c):
    b=io.BytesIO(); Image.new("RGB",(40,30),c).save(b,"PNG"); b.seek(0); return b
p=Presentation()
s=p.slides.add_slide(p.slide_layouts[0]); s.shapes.title.text="Quarterly review"; s.placeholders[1].text="Plant operations"
s.notes_slide.notes_text_frame.text="Say hello"
s=p.slides.add_slide(p.slide_layouts[1]); s.shapes.title.text="Results"; s.placeholders[1].text_frame.text="Uptime 99.2"
s.placeholders[1].text_frame.add_paragraph().text="Scrap down 4 percent"
s=p.slides.add_slide(p.slide_layouts[5]); s.shapes.title.text="Picture slide"; s.shapes.add_picture(png("red"),Inches(1),Inches(2),Inches(2),Inches(1.5))
s=p.slides.add_slide(p.slide_layouts[5]); s.shapes.title.text="Table slide"
t=s.shapes.add_table(2,2,Inches(1),Inches(2),Inches(4),Inches(1)).table; t.cell(0,0).text="a"; t.cell(1,1).text="b"
p.save(sys.argv[1]+"/py.pptx")
d=Document()
d.core_properties.title="Plant memo"
d.add_heading("Plant memo",1)
d.add_paragraph("First line of the memo.")
d.add_paragraph("Bullet one",style="List Bullet"); d.add_paragraph("Bullet two",style="List Bullet")
d.add_paragraph("Number one",style="List Number")
d.add_heading("Details",2)
d.add_picture(png("blue"),width=DI(1))
t=d.add_table(rows=2,cols=2); t.cell(0,0).text="x"; t.cell(1,1).text="y"
d.sections[0].header.paragraphs[0].text="Fireball header"
d.sections[0].footer.paragraphs[0].text="Fireball footer"
d.save(sys.argv[1]+"/py.docx")
