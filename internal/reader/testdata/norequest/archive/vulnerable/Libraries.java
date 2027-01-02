package tool;

import java.io.File;
import java.io.IOException;
import java.nio.file.Files;
import java.util.jar.JarEntry;
import java.util.jar.JarFile;

final class Libraries {
    void unpack(File archive, File folder) throws IOException {
        JarFile jar = new JarFile(archive);
        JarEntry entry = jar.entries().nextElement();
        File target = new File(folder, entry.getName());
        Files.copy(jar.getInputStream(entry), target.toPath());
    }
}
