package ai.embernet.hearth

import ai.embernet.hearth.pdfcore.Pdfcore
import ai.embernet.pdftools.PdfWriter

/** The shared PDF library writes through the Go `pdfcore` package (pdfcpu), bound into this app by gomobile. */
object GoPdfWriter : PdfWriter {
    override fun stamp(pdf: ByteArray, page: Int, png: ByteArray, x: Double, y: Double, w: Double, h: Double): ByteArray =
        Pdfcore.signPDF(pdf, page.toLong(), png, x, y, w, h, 0.0)

    override fun fromImages(pages: List<ByteArray>): ByteArray {
        val b = Pdfcore.newPDFBuilder()
        pages.forEach { b.addPage(it) }
        return b.bytes()
    }
}
