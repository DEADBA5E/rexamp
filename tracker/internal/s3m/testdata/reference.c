/* Prints raw 16-bit stereo from the C version of IBXM, to compare with this port:
   cc -I MICROMOD/ibxm-ac -o reference reference.c MICROMOD/ibxm-ac/ibxm.c
   ./reference SONG.s3m FRAMES > out.raw */
#include <stdio.h>
#include <stdlib.h>
#include "ibxm.h"

int main( int argc, char **argv ) {
	static char bytes[ 1 << 24 ];
	char message[ 64 ] = "";
	struct data data = { bytes, 0 };
	struct module *module;
	struct replay *replay;
	int *mix, n, i;
	long left;
	short out;
	FILE *f = argc == 3 ? fopen( argv[ 1 ], "rb" ) : NULL;
	if( !f ) return 1;
	data.length = fread( bytes, 1, sizeof bytes, f );
	module = module_load( &data, message );
	if( !module ) { fprintf( stderr, "%s\n", message ); return 1; }
	replay = new_replay( module, 44100, 1 );
	mix = malloc( calculate_mix_buf_len( 44100 ) * sizeof( int ) );
	if( !replay || !mix ) return 1;
	fprintf( stderr, "%d", replay_calculate_duration( replay ) );
	for( left = atol( argv[ 2 ] ) * 2; left > 0; ) {
		n = replay_get_audio( replay, mix, 0 ) * 2;
		for( i = 0; i < n && left > 0; i++, left-- ) {
			out = mix[ i ] > 32767 ? 32767 : mix[ i ] < -32768 ? -32768 : mix[ i ];
			fwrite( &out, 2, 1, stdout );
		}
	}
	return 0;
}
