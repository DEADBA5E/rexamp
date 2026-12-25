/* Prints raw 16-bit stereo from the C version of Micromod, to compare with this port:
   cc -I MICROMOD/micromod-c -o reference reference.c MICROMOD/micromod-c/micromod.c
   ./reference SONG.mod FRAMES > out.raw */
#include <stdio.h>
#include <stdlib.h>
#include "micromod.h"

int main( int argc, char **argv ) {
	static signed char data[ 1 << 24 ];
	static short buf[ 2048 ];
	long frames, n, i;
	FILE *f = argc == 3 ? fopen( argv[ 1 ], "rb" ) : NULL;
	if( !f || fread( data, 1, sizeof data, f ) < 1084 || micromod_initialise( data, 44100 ) ) return 1;
	for( frames = atol( argv[ 2 ] ); frames > 0; frames -= n ) {
		n = frames < 1024 ? frames : 1024;
		for( i = 0; i < 2048; i++ ) buf[ i ] = 0;
		micromod_get_audio( buf, n );
		fwrite( buf, 4, n, stdout );
	}
	return 0;
}
