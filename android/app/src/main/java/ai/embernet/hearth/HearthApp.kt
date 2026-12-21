package ai.embernet.hearth

import ai.embernet.pdftools.PdfTools
import android.app.Application

class HearthApp : Application() {
    override fun onCreate() {
        super.onCreate()
        PdfTools.writer = GoPdfWriter
    }
}
