//go:build cgo

package client

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security
#include <Security/Security.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <stdlib.h>
#include <string.h>
static int verifyHost(int fd, const char *path) {
 audit_token_t token;
 socklen_t size=sizeof(token);
 if (getsockopt(fd, SOL_LOCAL, LOCAL_PEERTOKEN, &token, &size) || size!=sizeof(token)) return 0;
 CFDataRef audit=CFDataCreate(NULL,(UInt8*)&token,sizeof(token));
 CFURLRef url=CFURLCreateFromFileSystemRepresentation(NULL,(const UInt8*)path,strlen(path),false);
 CFDictionaryRef attrs=CFDictionaryCreate(NULL,(const void**)&kSecGuestAttributeAudit,(const void**)&audit,1,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
 SecCodeRef live=NULL;
 SecStaticCodeRef expected=NULL,actual=NULL;
 CFDictionaryRef a=NULL,b=NULL;
 int ok=0;
 if (url && SecStaticCodeCreateWithPath(url,0,&expected)==0 &&
   SecStaticCodeCheckValidity(expected,kSecCSNoNetworkAccess,NULL)==0 &&
   SecCodeCopyGuestWithAttributes(NULL,attrs,0,&live)==0 &&
   SecCodeCheckValidity(live,0,NULL)==0 && SecCodeCopyStaticCode(live,0,&actual)==0 &&
   SecCodeCopySigningInformation(expected,kSecCSSigningInformation,&a)==0 &&
   SecCodeCopySigningInformation(actual,kSecCSSigningInformation,&b)==0){
  CFTypeRef x=CFDictionaryGetValue(a,kSecCodeInfoUnique),y=CFDictionaryGetValue(b,kSecCodeInfoUnique);
  ok=x&&y&&CFEqual(x,y);
 }
 if(a)CFRelease(a);
 if(b)CFRelease(b);
 if(expected)CFRelease(expected);
 if(actual)CFRelease(actual);
 if(live)CFRelease(live);
 if(url)CFRelease(url);
 CFRelease(attrs);
 CFRelease(audit);
 return ok;
}
*/
import "C"
import "unsafe"

func signedPeer(fd int) bool {
	path, err := bundledHelper()
	if err != nil {
		return false
	}
	text := C.CString(path)
	defer C.free(unsafe.Pointer(text))
	return C.verifyHost(C.int(fd), text) != 0
}
