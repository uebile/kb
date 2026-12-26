// Kotlin PSI parses source only. Scripts are never evaluated.
import org.jetbrains.kotlin.cli.jvm.compiler.EnvironmentConfigFiles;
import org.jetbrains.kotlin.cli.jvm.compiler.KotlinCoreEnvironment;
import org.jetbrains.kotlin.config.CompilerConfiguration;
import org.jetbrains.kotlin.psi.*;
import org.jetbrains.kotlin.com.intellij.openapi.util.Disposer;
import org.jetbrains.kotlin.com.intellij.psi.*;
import org.jetbrains.kotlin.com.intellij.psi.util.PsiTreeUtil;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.io.*;

class Syntax {
    static String ranges(KtPsiFactory factory, String text) {
        KtFile file = factory.createFile("Input.kt", text);
        if (PsiTreeUtil.findChildOfType(file, PsiErrorElement.class) != null) return "null";
        TreeMap<Integer,Integer> edits = new TreeMap<>();
        file.accept(new KtTreeVisitorVoid() {
            private void joinClause(PsiElement clause) {
                int end = clause.getTextRange().getStartOffset(), start=end;
                while (start>0 && Character.isWhitespace(text.charAt(start-1))) start--;
                if (start>0 && text.charAt(start-1)=='}' && text.substring(start,end).contains("\n"))
                    edits.put(start,end);
            }
            public void visitCatchSection(KtCatchClause clause) {
                joinClause(clause);
                super.visitCatchSection(clause);
            }
            public void visitFinallySection(KtFinallySection part) {
                joinClause(part);
                super.visitFinallySection(part);
            }
            public void visitClassBody(KtClassBody body) {
                var ds = body.getDeclarations();
                if (!ds.isEmpty() && body.getRBrace()!=null) {
                    int a = ds.get(ds.size()-1).getTextRange().getEndOffset();
                    int b = body.getRBrace().getTextRange().getStartOffset();
                    if (a<=b && text.substring(a,b).isBlank() && !text.substring(a,b).contains("\n")
                            && a>0 && text.charAt(a-1)!=';') edits.put(b,b);
                }
                super.visitClassBody(body);
            }
        });
        StringJoiner out = new StringJoiner(",", "[", "]");
        int pos=0, offset=0;
        for (var e: edits.entrySet()) {
            int a=e.getKey(), b=e.getValue();
            offset+=text.substring(pos,a).getBytes(StandardCharsets.UTF_8).length;
            int start=offset;
            offset+=text.substring(a,b).getBytes(StandardCharsets.UTF_8).length;
            pos=b;
            out.add("["+start+","+offset+"]");
        }
        return out.toString();
    }
    public static void main(String[] args)throws Exception {
        var scope=Disposer.newDisposable();
        try {
            var env=KotlinCoreEnvironment.createForProduction(scope,new CompilerConfiguration(),EnvironmentConfigFiles.JVM_CONFIG_FILES);
            var factory=new KtPsiFactory(env.getProject(),false);
            var reader=new BufferedReader(new InputStreamReader(System.in, StandardCharsets.US_ASCII));
            for(String row;(row=reader.readLine())!=null;) {
                byte[] data=Base64.getDecoder().decode(row.substring(row.indexOf(' ')+1));
                System.out.println(ranges(factory,new String(data,StandardCharsets.UTF_8)));
            }
        } finally { Disposer.dispose(scope); }
    }
}
