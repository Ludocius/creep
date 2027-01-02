package tool;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.net.URL;
import java.util.jar.JarFile;

final class Index {
    InputStream open(File archive) throws IOException {
        JarFile jar = new JarFile(archive);
        String address = jar.getManifest().getMainAttributes().getValue("Index-Address");
        URL url = new URL(address);
        return url.openStream();
    }
}
